package agent

import (
    "encoding/json"
    "time"
)

func mustJSON(v any) string {
    b, err := json.Marshal(v)
    if err != nil {
        return "{}"
    }
    return string(b)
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
