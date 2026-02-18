package providers

import (
    "bytes"
    "context"
    "encoding/json"
    "errors"
    "io"
    "mime/multipart"
    "net/http"
    "os"
    "path/filepath"
    "time"
)

type GroqTranscriptionProvider struct {
    APIKey string
    APIURL string
}

func NewGroqTranscriptionProvider(apiKey string) *GroqTranscriptionProvider {
    if apiKey == "" {
        apiKey = os.Getenv("GROQ_API_KEY")
    }
    return &GroqTranscriptionProvider{
        APIKey: apiKey,
        APIURL: "https://api.groq.com/openai/v1/audio/transcriptions",
    }
}

func (p *GroqTranscriptionProvider) Transcribe(ctx context.Context, filePath string) (string, error) {
    if p.APIKey == "" {
        return "", errors.New("GROQ API key not configured")
    }
    if _, err := os.Stat(filePath); err != nil {
        return "", err
    }

    var body bytes.Buffer
    writer := multipart.NewWriter(&body)

    file, err := os.Open(filePath)
    if err != nil {
        return "", err
    }
    defer file.Close()

    part, err := writer.CreateFormFile("file", filepath.Base(filePath))
    if err != nil {
        return "", err
    }
    if _, err := io.Copy(part, file); err != nil {
        return "", err
    }

    _ = writer.WriteField("model", "whisper-large-v3")
    _ = writer.Close()

    req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.APIURL, &body)
    if err != nil {
        return "", err
    }
    req.Header.Set("Authorization", "Bearer "+p.APIKey)
    req.Header.Set("Content-Type", writer.FormDataContentType())

    client := &http.Client{Timeout: 60 * time.Second}
    resp, err := client.Do(req)
    if err != nil {
        return "", err
    }
    defer resp.Body.Close()

    type response struct {
        Text string `json:"text"`
    }
    var parsed response
    if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
        return "", err
    }
    return parsed.Text, nil
}
