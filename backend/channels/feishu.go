package channels

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	lark "github.com/larksuite/oapi-sdk-go/v3"
	larkcore "github.com/larksuite/oapi-sdk-go/v3/core"
	larkdispatcher "github.com/larksuite/oapi-sdk-go/v3/event/dispatcher"
	larkim "github.com/larksuite/oapi-sdk-go/v3/service/im/v1"
	larkws "github.com/larksuite/oapi-sdk-go/v3/ws"

	"toybot/bus"
	"toybot/config"
)

const (
	feishuProcessedLimit           = 1000
	feishuRecentLimit              = 20
	feishuSDKLogLevel              = larkcore.LogLevelError
	feishuAttachmentFetchTimeout   = 20 * time.Second
	feishuAttachmentMaxPathNameLen = 120
)

var feishuMsgTypeMap = map[string]string{
	"image":   "[image]",
	"audio":   "[audio]",
	"file":    "[file]",
	"sticker": "[sticker]",
}

var feishuPathSafeRe = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)

type feishuAttachmentRef struct {
	Kind         string
	Key          string
	ResourceType string
}

type feishuAttachment struct {
	Kind         string `json:"kind"`
	Key          string `json:"key"`
	ResourceType string `json:"resource_type"`
	Path         string `json:"path,omitempty"`
	FileName     string `json:"file_name,omitempty"`
	Downloaded   bool   `json:"downloaded"`
}

type feishuRecentMessage struct {
	ChatID      string             `json:"chat_id"`
	MessageID   string             `json:"message_id"`
	ParentID    string             `json:"parent_id,omitempty"`
	RootID      string             `json:"root_id,omitempty"`
	MsgType     string             `json:"msg_type,omitempty"`
	Content     string             `json:"content"`
	Media       []string           `json:"media,omitempty"`
	Attachments []feishuAttachment `json:"attachments,omitempty"`
	UpdatedAtMS int64              `json:"updated_at_ms"`
}

type feishuRecentCache struct {
	order []string
	items map[string]feishuRecentMessage
}

type FeishuChannel struct {
	BaseChannel
	Config config.FeishuConfig

	client   *lark.Client
	wsClient *larkws.Client
	cancel   context.CancelFunc
	tempDir  string

	mu             sync.Mutex
	processed      map[string]struct{}
	processedOrder []string
	recent         map[string]*feishuRecentCache
}

func NewFeishuChannel(cfg config.FeishuConfig, bus *bus.MessageBus) *FeishuChannel {
	base := NewBaseChannel("feishu", bus, cfg.AllowFrom)
	ch := &FeishuChannel{
		BaseChannel: base,
		Config:      cfg,
		tempDir:     filepath.Join(os.TempDir(), "toybot-feishu-cache"),
		processed:   make(map[string]struct{}),
		recent:      make(map[string]*feishuRecentCache),
	}
	if bus != nil {
		bus.SubscribeOutbound("feishu", ch.Send)
	}
	return ch
}

func (c *FeishuChannel) Start(ctx context.Context) error {
	if c.Config.AppID == "" || c.Config.AppSecret == "" {
		log.Printf("Feishu: app_id/app_secret not configured")
		return nil
	}
	_ = os.MkdirAll(c.tempDir, 0o755)

	if c.client == nil {
		c.client = lark.NewClient(
			c.Config.AppID,
			c.Config.AppSecret,
			lark.WithLogLevel(feishuSDKLogLevel),
		)
	}

	dispatcher := larkdispatcher.NewEventDispatcher(
		c.Config.VerificationToken,
		c.Config.EncryptKey,
	)
	dispatcher.OnP2MessageReceiveV1(c.handleEvent)

	c.wsClient = larkws.NewClient(
		c.Config.AppID,
		c.Config.AppSecret,
		larkws.WithEventHandler(dispatcher),
		larkws.WithLogLevel(feishuSDKLogLevel),
	)

	runCtx, cancel := context.WithCancel(ctx)
	c.cancel = cancel
	c.setRunning(true)

	go func() {
		if err := c.wsClient.Start(runCtx); err != nil {
			log.Printf("Feishu WS error: %v", err)
		}
	}()

	<-runCtx.Done()
	c.setRunning(false)
	return nil
}

func (c *FeishuChannel) Stop() error {
	if c.cancel != nil {
		c.cancel()
	}
	c.setRunning(false)
	return nil
}

func (c *FeishuChannel) Send(ctx context.Context, msg bus.OutboundMessage) error {
	if c.Config.AppID == "" || c.Config.AppSecret == "" {
		return fmt.Errorf("Feishu: app_id/app_secret not configured")
	}
	if c.client == nil {
		c.client = lark.NewClient(
			c.Config.AppID,
			c.Config.AppSecret,
			lark.WithLogLevel(feishuSDKLogLevel),
		)
	}

	receiveIDType := "open_id"
	if strings.HasPrefix(msg.ChatID, "oc_") {
		receiveIDType = "chat_id"
	}

	contentBytes, _ := json.Marshal(map[string]string{"text": msg.Content})
	body := larkim.NewCreateMessageReqBodyBuilder().
		ReceiveId(msg.ChatID).
		MsgType("text").
		Content(string(contentBytes)).
		Build()

	req := larkim.NewCreateMessageReqBuilder().
		ReceiveIdType(receiveIDType).
		Body(body).
		Build()

	resp, err := c.client.Im.Message.Create(ctx, req)
	if err != nil {
		return err
	}
	if resp == nil || !resp.Success() {
		if resp == nil {
			return fmt.Errorf("Feishu send failed: empty response")
		}
		return fmt.Errorf("Feishu send failed: code=%d msg=%s", resp.Code, resp.Msg)
	}
	return nil
}

func (c *FeishuChannel) handleEvent(ctx context.Context, event *larkim.P2MessageReceiveV1) error {
	if event == nil || event.Event == nil || event.Event.Message == nil {
		return nil
	}

	sender := event.Event.Sender
	if sender != nil && sender.SenderType != nil && *sender.SenderType == "bot" {
		return nil
	}

	msg := event.Event.Message
	msgID := derefString(msg.MessageId)
	if msgID != "" && !c.markProcessed(msgID) {
		return nil
	}

	if msgID != "" {
		go c.addReaction(context.Background(), msgID, "THUMBSUP")
	}

	senderID := ""
	if sender != nil && sender.SenderId != nil {
		senderID = firstNonEmpty(derefString(sender.SenderId.OpenId), derefString(sender.SenderId.UserId))
	}

	chatID := derefString(msg.ChatId)
	chatType := derefString(msg.ChatType)
	msgType := derefString(msg.MessageType)
	parentID := derefString(msg.ParentId)
	rootID := derefString(msg.RootId)

	baseContent, baseMedia, attachments := c.extractInboundContent(msgType, derefString(msg.Content), chatID, msgID)
	if baseContent == "" {
		return nil
	}
	content := baseContent
	media := append([]string{}, baseMedia...)

	ref, hasRef := c.lookupRecentReference(chatID, msgID, parentID, rootID)
	if hasRef {
		content = mergeFeishuReferenceContent(content, ref)
		media = appendUniqueStrings(media, ref.Media...)
	}

	replyTo := chatID
	if chatType != "group" && chatType != "topic_group" {
		replyTo = senderID
	}
	if replyTo == "" {
		return nil
	}

	metadata := map[string]any{
		"message_id": msgID,
		"chat_type":  chatType,
		"msg_type":   msgType,
		"parent_id":  parentID,
		"root_id":    rootID,
	}
	if len(attachments) > 0 {
		metadata["attachment_paths"] = feishuAttachmentPaths(attachments)
	}
	if hasRef {
		metadata["referenced_message_id"] = ref.MessageID
		if len(ref.Attachments) > 0 {
			metadata["referenced_attachment_paths"] = feishuAttachmentPaths(ref.Attachments)
		}
	}

	c.storeRecentMessage(chatID, feishuRecentMessage{
		MessageID:   msgID,
		ParentID:    parentID,
		RootID:      rootID,
		MsgType:     msgType,
		Content:     baseContent,
		Media:       append([]string{}, baseMedia...),
		Attachments: cloneFeishuAttachments(attachments),
		UpdatedAtMS: nowMilli(),
	})

	go func() {
		_ = c.HandleMessage(ctx, senderID, replyTo, content, media, metadata)
	}()

	return nil
}

func (c *FeishuChannel) addReaction(ctx context.Context, messageID, emojiType string) {
	if c.client == nil || messageID == "" {
		return
	}

	body := larkim.NewCreateMessageReactionReqBodyBuilder().
		ReactionType(larkim.NewEmojiBuilder().EmojiType(emojiType).Build()).
		Build()

	req := larkim.NewCreateMessageReactionReqBuilder().
		MessageId(messageID).
		Body(body).
		Build()

	resp, err := c.client.Im.MessageReaction.Create(ctx, req)
	if err != nil || resp == nil || !resp.Success() {
		return
	}
}

func (c *FeishuChannel) markProcessed(id string) bool {
	if id == "" {
		return true
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	if _, exists := c.processed[id]; exists {
		return false
	}
	c.processed[id] = struct{}{}
	c.processedOrder = append(c.processedOrder, id)
	if len(c.processedOrder) > feishuProcessedLimit {
		over := len(c.processedOrder) - feishuProcessedLimit
		for i := 0; i < over; i++ {
			delete(c.processed, c.processedOrder[i])
		}
		c.processedOrder = c.processedOrder[over:]
	}
	return true
}

func (c *FeishuChannel) extractInboundContent(msgType, raw, chatID, messageID string) (string, []string, []feishuAttachment) {
	text := c.extractTextContent(msgType, raw)
	refs := extractFeishuAttachmentRefs(msgType, raw)

	attachments := make([]feishuAttachment, 0, len(refs))
	media := []string{}
	for _, ref := range refs {
		att := c.fetchAttachment(chatID, messageID, ref)
		attachments = append(attachments, att)
		if att.Downloaded && att.ResourceType == "image" && att.Path != "" {
			media = append(media, att.Path)
		}
	}

	if text == "" {
		if mapped, ok := feishuMsgTypeMap[msgType]; ok {
			text = mapped
		}
	}

	if len(attachments) > 0 {
		lines := []string{}
		for _, att := range attachments {
			if att.Path != "" {
				lines = append(lines, fmt.Sprintf("[attachment:%s] %s", att.Kind, att.Path))
			} else {
				lines = append(lines, fmt.Sprintf("[attachment:%s] key=%s", att.Kind, att.Key))
			}
		}
		if text == "" {
			text = strings.Join(lines, "\n")
		} else {
			text = text + "\n" + strings.Join(lines, "\n")
		}
	}

	if text == "" {
		if msgType != "" {
			text = fmt.Sprintf("[%s]", msgType)
		} else {
			text = raw
		}
	}

	return strings.TrimSpace(text), appendUniqueStrings(nil, media...), attachments
}

func (c *FeishuChannel) extractTextContent(msgType, raw string) string {
	if raw == "" && msgType == "" {
		return ""
	}
	switch msgType {
	case "text":
		var payload struct {
			Text string `json:"text"`
		}
		if err := json.Unmarshal([]byte(raw), &payload); err == nil && strings.TrimSpace(payload.Text) != "" {
			return strings.TrimSpace(payload.Text)
		}
		return strings.TrimSpace(raw)
	case "post":
		if text := parseFeishuPostText(raw); text != "" {
			return text
		}
		return ""
	default:
		return ""
	}
}

func (c *FeishuChannel) fetchAttachment(chatID, messageID string, ref feishuAttachmentRef) feishuAttachment {
	att := feishuAttachment{
		Kind:         ref.Kind,
		Key:          ref.Key,
		ResourceType: ref.ResourceType,
		Downloaded:   false,
	}
	if c.client == nil || strings.TrimSpace(messageID) == "" || strings.TrimSpace(ref.Key) == "" {
		return att
	}

	dlCtx, cancel := context.WithTimeout(context.Background(), feishuAttachmentFetchTimeout)
	defer cancel()

	req := larkim.NewGetMessageResourceReqBuilder().
		MessageId(messageID).
		FileKey(ref.Key).
		Type(ref.ResourceType).
		Build()

	resp, err := c.client.Im.MessageResource.Get(dlCtx, req)
	if err != nil || resp == nil || resp.File == nil {
		return att
	}

	chatPart := sanitizeFeishuPathPart(chatID)
	if chatPart == "" {
		chatPart = "unknown-chat"
	}
	msgPart := sanitizeFeishuPathPart(messageID)
	if msgPart == "" {
		msgPart = "unknown-message"
	}

	dir := filepath.Join(c.tempDir, chatPart, msgPart)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return att
	}

	name := sanitizeFeishuPathPart(strings.TrimSpace(resp.FileName))
	if name == "" {
		name = sanitizeFeishuPathPart(ref.Key)
	}
	if name == "" {
		name = "attachment"
	}
	if len(name) > feishuAttachmentMaxPathNameLen {
		name = name[:feishuAttachmentMaxPathNameLen]
	}
	if filepath.Ext(name) == "" {
		if ref.ResourceType == "image" {
			name += ".img"
		} else {
			name += ".bin"
		}
	}

	path := uniqueFeishuFilePath(dir, name)
	f, err := os.Create(path)
	if err != nil {
		return att
	}
	_, copyErr := io.Copy(f, resp.File)
	closeErr := f.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(path)
		return att
	}

	att.Path = path
	att.FileName = filepath.Base(path)
	att.Downloaded = true
	return att
}

func (c *FeishuChannel) lookupRecentReference(chatID, messageID, parentID, rootID string) (feishuRecentMessage, bool) {
	if chatID == "" {
		return feishuRecentMessage{}, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	cache := c.recent[chatID]
	if cache == nil {
		return feishuRecentMessage{}, false
	}
	// Only treat references as context when the user explicitly replied to a parent message.
	// Using root_id alone is too broad and can leak stale intent (e.g. old cron requests)
	// into unrelated new turns in the same thread.
	if strings.TrimSpace(parentID) == "" {
		return feishuRecentMessage{}, false
	}
	if parentID != messageID {
		if item, ok := cache.items[parentID]; ok {
			return cloneFeishuRecentMessage(item), true
		}
	}
	if rootID != "" && rootID != messageID && rootID != parentID {
		if item, ok := cache.items[rootID]; ok {
			return cloneFeishuRecentMessage(item), true
		}
	}
	return feishuRecentMessage{}, false
}

func (c *FeishuChannel) storeRecentMessage(chatID string, item feishuRecentMessage) {
	if chatID == "" || item.MessageID == "" {
		return
	}
	item.ChatID = chatID
	var evicted []feishuRecentMessage

	c.mu.Lock()
	cache := c.recent[chatID]
	if cache == nil {
		cache = &feishuRecentCache{items: make(map[string]feishuRecentMessage)}
		c.recent[chatID] = cache
	}
	if old, ok := cache.items[item.MessageID]; ok {
		evicted = append(evicted, old)
		cache.order = removeFeishuID(cache.order, item.MessageID)
	}
	cache.items[item.MessageID] = cloneFeishuRecentMessage(item)
	cache.order = append(cache.order, item.MessageID)

	for len(cache.order) > feishuRecentLimit {
		oldID := cache.order[0]
		cache.order = cache.order[1:]
		oldItem, ok := cache.items[oldID]
		if ok {
			evicted = append(evicted, oldItem)
			delete(cache.items, oldID)
		}
	}
	c.mu.Unlock()

	persistFeishuRecentMessage(c.tempDir, item)
	for _, old := range evicted {
		cleanupFeishuMessageFiles(c.tempDir, old)
	}
}

func removeFeishuID(order []string, target string) []string {
	if len(order) == 0 {
		return order
	}
	out := order[:0]
	for _, id := range order {
		if id != target {
			out = append(out, id)
		}
	}
	return out
}

func cleanupFeishuMessageFiles(tempRoot string, msg feishuRecentMessage) {
	dirs := map[string]struct{}{}
	for _, att := range msg.Attachments {
		if att.Path == "" {
			continue
		}
		dirs[filepath.Dir(att.Path)] = struct{}{}
	}
	for dir := range dirs {
		_ = os.RemoveAll(dir)
	}
	if msg.ChatID != "" && msg.MessageID != "" {
		chatPart := sanitizeFeishuPathPart(msg.ChatID)
		msgPart := sanitizeFeishuPathPart(msg.MessageID)
		if chatPart != "" && msgPart != "" {
			_ = os.Remove(filepath.Join(tempRoot, chatPart, msgPart+".json"))
		}
	}
}

func mergeFeishuReferenceContent(current string, ref feishuRecentMessage) string {
	parts := []string{"[referenced_message]", fmt.Sprintf("id: %s", ref.MessageID)}
	if ref.MsgType != "" {
		parts = append(parts, fmt.Sprintf("type: %s", ref.MsgType))
	}
	if strings.TrimSpace(ref.Content) != "" {
		parts = append(parts, "content:")
		parts = append(parts, ref.Content)
	}
	if len(ref.Attachments) > 0 {
		parts = append(parts, "attachments:")
		for _, att := range ref.Attachments {
			if att.Path != "" {
				parts = append(parts, fmt.Sprintf("- %s: %s", att.Kind, att.Path))
			} else {
				parts = append(parts, fmt.Sprintf("- %s: key=%s", att.Kind, att.Key))
			}
		}
	}
	block := strings.Join(parts, "\n")
	if strings.TrimSpace(current) == "" {
		return block
	}
	return current + "\n\n" + block
}

func parseFeishuPostText(raw string) string {
	var payload map[string]any
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		return ""
	}
	texts := []string{}
	collectFeishuPostText(payload, &texts)
	texts = uniqueNonEmptyStrings(texts)
	if len(texts) == 0 {
		return ""
	}
	return strings.Join(texts, " ")
}

func collectFeishuPostText(v any, out *[]string) {
	switch t := v.(type) {
	case map[string]any:
		for k, value := range t {
			switch k {
			case "text", "title":
				if s, ok := value.(string); ok {
					s = strings.TrimSpace(s)
					if s != "" {
						*out = append(*out, s)
					}
				}
			}
			collectFeishuPostText(value, out)
		}
	case []any:
		for _, item := range t {
			collectFeishuPostText(item, out)
		}
	}
}

func extractFeishuAttachmentRefs(msgType, raw string) []feishuAttachmentRef {
	var payload map[string]any
	_ = json.Unmarshal([]byte(raw), &payload)

	imageKeys := map[string]struct{}{}
	fileKeys := map[string]struct{}{}

	if payload != nil {
		collectFeishuAttachmentKeys(payload, imageKeys, fileKeys)
	}

	refs := []feishuAttachmentRef{}
	switch msgType {
	case "image":
		refs = append(refs, refsFromKeys(imageKeys, "image", "image")...)
	case "file":
		refs = append(refs, refsFromKeys(fileKeys, "file", "file")...)
	case "audio":
		refs = append(refs, refsFromKeys(fileKeys, "audio", "file")...)
	case "sticker":
		refs = append(refs, refsFromKeys(fileKeys, "sticker", "file")...)
	case "media":
		refs = append(refs, refsFromKeys(imageKeys, "image", "image")...)
		refs = append(refs, refsFromKeys(fileKeys, "media", "file")...)
	default:
		refs = append(refs, refsFromKeys(imageKeys, "image", "image")...)
		refs = append(refs, refsFromKeys(fileKeys, "file", "file")...)
	}

	return dedupeFeishuAttachmentRefs(refs)
}

func refsFromKeys(keys map[string]struct{}, kind, resourceType string) []feishuAttachmentRef {
	if len(keys) == 0 {
		return nil
	}
	sorted := make([]string, 0, len(keys))
	for k := range keys {
		sorted = append(sorted, k)
	}
	sort.Strings(sorted)

	out := make([]feishuAttachmentRef, 0, len(sorted))
	for _, key := range sorted {
		out = append(out, feishuAttachmentRef{Kind: kind, Key: key, ResourceType: resourceType})
	}
	return out
}

func collectFeishuAttachmentKeys(v any, imageKeys, fileKeys map[string]struct{}) {
	switch t := v.(type) {
	case map[string]any:
		for k, value := range t {
			switch k {
			case "image_key":
				if s, ok := value.(string); ok {
					s = strings.TrimSpace(s)
					if s != "" {
						imageKeys[s] = struct{}{}
					}
				}
			case "file_key":
				if s, ok := value.(string); ok {
					s = strings.TrimSpace(s)
					if s != "" {
						fileKeys[s] = struct{}{}
					}
				}
			}
			collectFeishuAttachmentKeys(value, imageKeys, fileKeys)
		}
	case []any:
		for _, item := range t {
			collectFeishuAttachmentKeys(item, imageKeys, fileKeys)
		}
	}
}

func dedupeFeishuAttachmentRefs(refs []feishuAttachmentRef) []feishuAttachmentRef {
	if len(refs) <= 1 {
		return refs
	}
	seen := map[string]struct{}{}
	out := make([]feishuAttachmentRef, 0, len(refs))
	for _, ref := range refs {
		key := ref.Kind + "|" + ref.ResourceType + "|" + ref.Key
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, ref)
	}
	return out
}

func feishuAttachmentPaths(atts []feishuAttachment) []string {
	paths := []string{}
	for _, att := range atts {
		if strings.TrimSpace(att.Path) != "" {
			paths = append(paths, att.Path)
		}
	}
	return appendUniqueStrings(nil, paths...)
}

func cloneFeishuAttachments(atts []feishuAttachment) []feishuAttachment {
	if len(atts) == 0 {
		return nil
	}
	out := make([]feishuAttachment, len(atts))
	copy(out, atts)
	return out
}

func cloneFeishuRecentMessage(src feishuRecentMessage) feishuRecentMessage {
	return feishuRecentMessage{
		ChatID:      src.ChatID,
		MessageID:   src.MessageID,
		ParentID:    src.ParentID,
		RootID:      src.RootID,
		MsgType:     src.MsgType,
		Content:     src.Content,
		Media:       append([]string{}, src.Media...),
		Attachments: cloneFeishuAttachments(src.Attachments),
		UpdatedAtMS: src.UpdatedAtMS,
	}
}

func appendUniqueStrings(base []string, values ...string) []string {
	seen := map[string]struct{}{}
	out := make([]string, 0, len(base)+len(values))
	for _, v := range base {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	for _, v := range values {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}

func uniqueNonEmptyStrings(values []string) []string {
	return appendUniqueStrings(nil, values...)
}

func uniqueFeishuFilePath(dir, name string) string {
	path := filepath.Join(dir, name)
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return path
	}
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	for i := 1; i < 1000; i++ {
		candidate := filepath.Join(dir, fmt.Sprintf("%s-%d%s", base, i, ext))
		if _, err := os.Stat(candidate); os.IsNotExist(err) {
			return candidate
		}
	}
	return filepath.Join(dir, fmt.Sprintf("%d-%s", time.Now().UnixNano(), name))
}

func sanitizeFeishuPathPart(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return ""
	}
	v = feishuPathSafeRe.ReplaceAllString(v, "_")
	v = strings.Trim(v, "._-")
	if v == "" {
		return ""
	}
	return v
}

func nowMilli() int64 {
	return time.Now().UnixMilli()
}

func persistFeishuRecentMessage(tempRoot string, msg feishuRecentMessage) {
	chatPart := sanitizeFeishuPathPart(msg.ChatID)
	msgPart := sanitizeFeishuPathPart(msg.MessageID)
	if chatPart == "" || msgPart == "" {
		return
	}
	chatDir := filepath.Join(tempRoot, chatPart)
	if err := os.MkdirAll(chatDir, 0o755); err != nil {
		return
	}
	path := filepath.Join(chatDir, msgPart+".json")
	buf, err := json.MarshalIndent(msg, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(path, buf, 0o644)
}

func derefString(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
