package cron

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/gorhill/cronexpr"
)

type JobHandler func(context.Context, CronJob) (string, error)

type CronService struct {
	StorePath string
	OnJob     JobHandler

	mu      sync.Mutex
	store   *CronStore
	running bool
	timer   *time.Timer
}

func NewCronService(storePath string, onJob JobHandler) *CronService {
	return &CronService{
		StorePath: storePath,
		OnJob:     onJob,
	}
}

func (s *CronService) loadStore() *CronStore {
	if s.store != nil {
		return s.store
	}
	store := &CronStore{Version: 1, Jobs: []CronJob{}}
	if s.StorePath == "" {
		s.store = store
		return store
	}
	if _, err := os.Stat(s.StorePath); err == nil {
		if raw, err := os.ReadFile(s.StorePath); err == nil {
			if err := json.Unmarshal(raw, store); err == nil {
				changed := false
				if compacted, compactChanged := compactCronJobs(store.Jobs); compactChanged {
					store.Jobs = compacted
					changed = true
				}
				s.store = store
				if changed {
					_ = s.saveStore()
				}
				return store
			}
		}
	}
	s.store = store
	return store
}

func (s *CronService) saveStore() error {
	if s.store == nil {
		return nil
	}
	if s.StorePath == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(s.StorePath), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(s.store, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(s.StorePath, raw, 0o644)
}

func (s *CronService) Start(ctx context.Context) error {
	s.mu.Lock()
	s.running = true
	s.loadStore()
	s.recomputeNextRuns()
	_ = s.saveStore()
	s.armTimer(ctx)
	s.mu.Unlock()
	return nil
}

func (s *CronService) Stop() {
	s.mu.Lock()
	s.running = false
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	s.mu.Unlock()
}

func (s *CronService) recomputeNextRuns() {
	if s.store == nil {
		return
	}
	now := nowMS()
	for i := range s.store.Jobs {
		job := &s.store.Jobs[i]
		if !job.Enabled {
			job.State.NextRunAtMS = 0
			continue
		}
		next := computeNextRun(job.Schedule, now)
		if next != nil {
			job.State.NextRunAtMS = *next
		} else {
			job.State.NextRunAtMS = 0
		}
	}
}

func (s *CronService) nextWakeMS() int64 {
	if s.store == nil {
		return 0
	}
	min := int64(0)
	for _, job := range s.store.Jobs {
		if !job.Enabled || job.State.NextRunAtMS == 0 {
			continue
		}
		if min == 0 || job.State.NextRunAtMS < min {
			min = job.State.NextRunAtMS
		}
	}
	return min
}

func (s *CronService) armTimer(ctx context.Context) {
	if !s.running {
		return
	}
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	next := s.nextWakeMS()
	if next == 0 {
		return
	}
	delay := time.Duration(maxInt64(0, next-nowMS())) * time.Millisecond
	s.timer = time.AfterFunc(delay, func() {
		s.onTimer(ctx)
	})
}

func (s *CronService) onTimer(ctx context.Context) {
	s.mu.Lock()
	if !s.running || s.store == nil {
		s.mu.Unlock()
		return
	}
	now := nowMS()
	due := []CronJob{}
	for _, job := range s.store.Jobs {
		if job.Enabled && job.State.NextRunAtMS > 0 && now >= job.State.NextRunAtMS {
			due = append(due, job)
		}
	}
	s.mu.Unlock()

	for _, job := range due {
		_ = s.executeJob(ctx, job.ID)
	}

	s.mu.Lock()
	_ = s.saveStore()
	s.armTimer(ctx)
	s.mu.Unlock()
}

func (s *CronService) executeJob(ctx context.Context, jobID string) error {
	s.mu.Lock()
	if s.store == nil {
		s.mu.Unlock()
		return errors.New("store not loaded")
	}
	var job *CronJob
	for i := range s.store.Jobs {
		if s.store.Jobs[i].ID == jobID {
			job = &s.store.Jobs[i]
			break
		}
	}
	if job == nil {
		s.mu.Unlock()
		return errors.New("job not found")
	}
	job.State.LastRunAtMS = nowMS()
	s.mu.Unlock()

	if s.OnJob != nil {
		if _, err := s.OnJob(ctx, *job); err != nil {
			s.mu.Lock()
			job.State.LastStatus = "error"
			job.State.LastError = err.Error()
			s.mu.Unlock()
		} else {
			s.mu.Lock()
			job.State.LastStatus = "ok"
			job.State.LastError = ""
			s.mu.Unlock()
		}
	}

	s.mu.Lock()
	job.UpdatedAtMS = nowMS()
	if job.Schedule.Kind == ScheduleAt {
		if job.DeleteAfterRun {
			s.store.Jobs = filterJobs(s.store.Jobs, job.ID)
		} else {
			job.Enabled = false
			job.State.NextRunAtMS = 0
		}
	} else {
		next := computeNextRun(job.Schedule, nowMS())
		if next != nil {
			job.State.NextRunAtMS = *next
		} else {
			job.State.NextRunAtMS = 0
		}
	}
	s.mu.Unlock()
	return nil
}

func (s *CronService) ListJobs(includeDisabled bool) []CronJob {
	s.mu.Lock()
	defer s.mu.Unlock()
	store := s.loadStore()
	jobs := make([]CronJob, 0, len(store.Jobs))
	for _, job := range store.Jobs {
		if includeDisabled || job.Enabled {
			jobs = append(jobs, job)
		}
	}
	sort.Slice(jobs, func(i, j int) bool {
		return jobs[i].State.NextRunAtMS < jobs[j].State.NextRunAtMS
	})
	return jobs
}

func (s *CronService) AddJob(name string, schedule CronSchedule, message string, deliver bool, channel, to string, deleteAfterRun bool) (CronJob, error) {
	return s.AddJobWithKind(name, schedule, message, deliver, channel, to, deleteAfterRun, string(PayloadKindAgentTurn))
}

func (s *CronService) AddJobWithKind(name string, schedule CronSchedule, message string, deliver bool, channel, to string, deleteAfterRun bool, kind string) (CronJob, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if strings.TrimSpace(kind) == "" {
		kind = string(PayloadKindAgentTurn)
	}
	payload := CronPayload{
		Kind:    kind,
		Message: message,
		Deliver: deliver,
		Channel: channel,
		To:      to,
	}
	return s.addJobLocked(name, schedule, payload, deleteAfterRun)
}

func (s *CronService) AddExecJob(name string, schedule CronSchedule, command string, args []string, workingDir string, timeoutSec int, deliver bool, channel, to string, deleteAfterRun bool) (CronJob, error) {
	return s.AddExecJobWithEnv(name, schedule, command, args, workingDir, timeoutSec, deliver, channel, to, deleteAfterRun, nil)
}

func (s *CronService) AddExecJobWithEnv(name string, schedule CronSchedule, command string, args []string, workingDir string, timeoutSec int, deliver bool, channel, to string, deleteAfterRun bool, execEnv map[string]string) (CronJob, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if strings.TrimSpace(command) == "" {
		return CronJob{}, fmt.Errorf("exec command is required")
	}
	if timeoutSec <= 0 {
		timeoutSec = 120
	}
	payload := CronPayload{
		Kind:           string(PayloadKindExec),
		Deliver:        deliver,
		Channel:        channel,
		To:             to,
		ExecCommand:    strings.TrimSpace(command),
		ExecArgs:       append([]string{}, args...),
		ExecWorkingDir: strings.TrimSpace(workingDir),
		ExecTimeoutSec: timeoutSec,
		ExecEnv:        normalizeExecEnv(execEnv),
	}
	return s.addJobLocked(name, schedule, payload, deleteAfterRun)
}

func (s *CronService) AddStoneScriptJob(name string, schedule CronSchedule, script string, extraArgs []string, stoneBin string, workingDir string, timeoutSec int, deliver bool, channel, to string, deleteAfterRun bool) (CronJob, error) {
	return s.AddStoneScriptJobWithEnv(name, schedule, script, extraArgs, stoneBin, workingDir, timeoutSec, deliver, channel, to, deleteAfterRun, nil)
}

func (s *CronService) AddStoneScriptJobWithEnv(name string, schedule CronSchedule, script string, extraArgs []string, stoneBin string, workingDir string, timeoutSec int, deliver bool, channel, to string, deleteAfterRun bool, execEnv map[string]string) (CronJob, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if strings.TrimSpace(script) == "" {
		return CronJob{}, fmt.Errorf("stone script is required")
	}
	if timeoutSec <= 0 {
		timeoutSec = 120
	}
	payload := CronPayload{
		Kind:           string(PayloadKindStoneScript),
		Deliver:        deliver,
		Channel:        channel,
		To:             to,
		StoneScript:    strings.TrimSpace(script),
		StoneArgs:      append([]string{}, extraArgs...),
		StoneBin:       strings.TrimSpace(stoneBin),
		ExecWorkingDir: strings.TrimSpace(workingDir),
		ExecTimeoutSec: timeoutSec,
		ExecEnv:        normalizeExecEnv(execEnv),
	}
	return s.addJobLocked(name, schedule, payload, deleteAfterRun)
}

func (s *CronService) addJobLocked(name string, schedule CronSchedule, payload CronPayload, deleteAfterRun bool) (CronJob, error) {
	store := s.loadStore()
	now := nowMS()
	if schedule.Kind == ScheduleAt && schedule.AtMS > 0 && schedule.AtMS <= now {
		return CronJob{}, fmt.Errorf("at time must be in the future")
	}
	if strings.TrimSpace(payload.Kind) == "" {
		payload.Kind = string(PayloadKindAgentTurn)
	}
	job := CronJob{
		ID:             randID(),
		Name:           name,
		Enabled:        true,
		Schedule:       schedule,
		Payload:        payload,
		State:          CronJobState{},
		CreatedAtMS:    now,
		UpdatedAtMS:    now,
		DeleteAfterRun: deleteAfterRun,
	}
	if next := computeNextRun(schedule, now); next != nil {
		job.State.NextRunAtMS = *next
	}
	store.Jobs = removeConflictingCronJobs(store.Jobs, schedule, payload)
	store.Jobs = append(store.Jobs, job)
	if compacted, changed := compactCronJobs(store.Jobs); changed {
		store.Jobs = compacted
	}
	if err := s.saveStore(); err != nil {
		return CronJob{}, err
	}
	s.armTimer(context.Background())
	return job, nil
}

func (s *CronService) RemoveJob(jobID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	store := s.loadStore()
	before := len(store.Jobs)
	store.Jobs = filterJobs(store.Jobs, jobID)
	removed := len(store.Jobs) < before
	if removed {
		_ = s.saveStore()
		s.armTimer(context.Background())
	}
	return removed
}

func (s *CronService) EnableJob(jobID string, enabled bool) *CronJob {
	s.mu.Lock()
	defer s.mu.Unlock()
	store := s.loadStore()
	for i := range store.Jobs {
		if store.Jobs[i].ID == jobID {
			store.Jobs[i].Enabled = enabled
			store.Jobs[i].UpdatedAtMS = nowMS()
			if enabled {
				if next := computeNextRun(store.Jobs[i].Schedule, nowMS()); next != nil {
					store.Jobs[i].State.NextRunAtMS = *next
				}
			} else {
				store.Jobs[i].State.NextRunAtMS = 0
			}
			_ = s.saveStore()
			s.armTimer(context.Background())
			return &store.Jobs[i]
		}
	}
	return nil
}

func (s *CronService) RunJob(ctx context.Context, jobID string, force bool) bool {
	s.mu.Lock()
	store := s.loadStore()
	var job *CronJob
	for i := range store.Jobs {
		if store.Jobs[i].ID == jobID {
			job = &store.Jobs[i]
			break
		}
	}
	s.mu.Unlock()

	if job == nil {
		return false
	}
	if !force && !job.Enabled {
		return false
	}
	_ = s.executeJob(ctx, jobID)
	s.mu.Lock()
	_ = s.saveStore()
	s.armTimer(ctx)
	s.mu.Unlock()
	return true
}

func (s *CronService) Status() map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	store := s.loadStore()
	return map[string]any{
		"enabled":         s.running,
		"jobs":            len(store.Jobs),
		"next_wake_at_ms": s.nextWakeMS(),
	}
}

func removeConflictingCronJobs(jobs []CronJob, schedule CronSchedule, payload CronPayload) []CronJob {
	if normalizePayloadKind(payload.Kind) != PayloadKindStoneScript {
		return jobs
	}
	targetKey := cronDeliveryScheduleKey(schedule, payload.Channel, payload.To)
	if targetKey == "" {
		return jobs
	}

	out := jobs[:0]
	for _, job := range jobs {
		if cronDeliveryScheduleKey(job.Schedule, job.Payload.Channel, job.Payload.To) != targetKey {
			out = append(out, job)
			continue
		}
		kind := normalizePayloadKind(job.Payload.Kind)
		if kind == PayloadKindMessage || kind == PayloadKindAgentTurn || kind == PayloadKindStoneScript {
			continue
		}
		out = append(out, job)
	}
	return out
}

func compactCronJobs(jobs []CronJob) ([]CronJob, bool) {
	stoneLatestByKey := map[string]int{}
	changed := false

	for i, job := range jobs {
		if normalizePayloadKind(job.Payload.Kind) != PayloadKindStoneScript {
			continue
		}
		key := cronDeliveryScheduleKey(job.Schedule, job.Payload.Channel, job.Payload.To)
		if key == "" {
			continue
		}
		prev, ok := stoneLatestByKey[key]
		if !ok || cronJobFreshness(job) >= cronJobFreshness(jobs[prev]) {
			stoneLatestByKey[key] = i
		}
	}
	if len(stoneLatestByKey) == 0 {
		return jobs, false
	}

	out := jobs[:0]
	for i, job := range jobs {
		key := cronDeliveryScheduleKey(job.Schedule, job.Payload.Channel, job.Payload.To)
		if key == "" {
			out = append(out, job)
			continue
		}
		stoneIdx, hasStone := stoneLatestByKey[key]
		if !hasStone {
			out = append(out, job)
			continue
		}
		kind := normalizePayloadKind(job.Payload.Kind)
		if kind == PayloadKindMessage || kind == PayloadKindAgentTurn {
			changed = true
			continue
		}
		if kind == PayloadKindStoneScript && i != stoneIdx {
			changed = true
			continue
		}
		out = append(out, job)
	}
	return out, changed
}

func cronDeliveryScheduleKey(schedule CronSchedule, channel, to string) string {
	ch := strings.TrimSpace(channel)
	dest := strings.TrimSpace(to)
	if ch == "" || dest == "" {
		return ""
	}
	return fmt.Sprintf("%s|%s|%s", cronScheduleKey(schedule), ch, dest)
}

func cronScheduleKey(schedule CronSchedule) string {
	switch schedule.Kind {
	case ScheduleCron:
		return fmt.Sprintf("cron:%s", strings.TrimSpace(schedule.Expr))
	case ScheduleEvery:
		return fmt.Sprintf("every:%d", schedule.EveryMS)
	case ScheduleAt:
		return fmt.Sprintf("at:%d", schedule.AtMS)
	default:
		return fmt.Sprintf("%s:%d:%d:%s", schedule.Kind, schedule.AtMS, schedule.EveryMS, strings.TrimSpace(schedule.Expr))
	}
}

func normalizePayloadKind(raw string) PayloadKind {
	kind := PayloadKind(strings.TrimSpace(raw))
	if kind == "" {
		return PayloadKindAgentTurn
	}
	return kind
}

func cronJobFreshness(job CronJob) int64 {
	if job.UpdatedAtMS > 0 {
		return job.UpdatedAtMS
	}
	return job.CreatedAtMS
}

func normalizeExecEnv(raw map[string]string) map[string]string {
	if len(raw) == 0 {
		return nil
	}
	out := map[string]string{}
	for k, v := range raw {
		key := strings.TrimSpace(k)
		if key == "" {
			continue
		}
		val := strings.TrimSpace(v)
		if val == "" {
			continue
		}
		out[key] = val
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func computeNextRun(schedule CronSchedule, now int64) *int64 {
	switch schedule.Kind {
	case ScheduleAt:
		if schedule.AtMS > now {
			v := schedule.AtMS
			return &v
		}
		return nil
	case ScheduleEvery:
		if schedule.EveryMS <= 0 {
			return nil
		}
		v := now + schedule.EveryMS
		return &v
	case ScheduleCron:
		return computeCronNext(schedule.Expr, now)
	default:
		return nil
	}
}

func computeCronNext(expr string, now int64) *int64 {
	if strings.TrimSpace(expr) == "" {
		return nil
	}
	schedule, err := cronexpr.Parse(expr)
	if err != nil {
		return nil
	}
	next := schedule.Next(time.UnixMilli(now).In(time.Local))
	if next.IsZero() {
		return nil
	}
	v := next.UnixMilli()
	return &v
}

func filterJobs(jobs []CronJob, id string) []CronJob {
	out := jobs[:0]
	for _, job := range jobs {
		if job.ID != id {
			out = append(out, job)
		}
	}
	return out
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func randID() string {
	const charset = "abcdefghijklmnopqrstuvwxyz0123456789"
	b := make([]byte, 8)
	t := time.Now().UnixNano()
	for i := range b {
		b[i] = charset[int(t)%len(charset)]
		t = t / 7
		if t == 0 {
			t = time.Now().UnixNano()
		}
	}
	return string(b)
}
