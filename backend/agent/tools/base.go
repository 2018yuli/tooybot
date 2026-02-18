package tools

import (
    "fmt"
)

type Tool interface {
    Name() string
    Description() string
    Parameters() map[string]any
    Execute(params map[string]any) (string, error)
}

func ValidateParams(schema map[string]any, params map[string]any) []string {
    if schema == nil {
        return nil
    }
    if t, ok := schema["type"].(string); ok && t != "object" {
        return []string{fmt.Sprintf("schema must be object type, got %q", t)}
    }
    return validate(params, schema, "parameter")
}

func validate(val any, schema map[string]any, path string) []string {
    errors := []string{}
    t, _ := schema["type"].(string)

    if t != "" && !typeMatches(val, t) {
        return []string{fmt.Sprintf("%s should be %s", path, t)}
    }

    if enum, ok := schema["enum"].([]any); ok {
        found := false
        for _, item := range enum {
            if item == val {
                found = true
                break
            }
        }
        if !found {
            errors = append(errors, fmt.Sprintf("%s must be one of %v", path, enum))
        }
    }

    if t == "number" || t == "integer" {
        if min, ok := schema["minimum"].(float64); ok {
            if asFloat(val) < min {
                errors = append(errors, fmt.Sprintf("%s must be >= %v", path, min))
            }
        }
        if max, ok := schema["maximum"].(float64); ok {
            if asFloat(val) > max {
                errors = append(errors, fmt.Sprintf("%s must be <= %v", path, max))
            }
        }
    }

    if t == "string" {
        if min, ok := schema["minLength"].(float64); ok {
            if len(fmt.Sprintf("%v", val)) < int(min) {
                errors = append(errors, fmt.Sprintf("%s must be at least %v chars", path, min))
            }
        }
        if max, ok := schema["maxLength"].(float64); ok {
            if len(fmt.Sprintf("%v", val)) > int(max) {
                errors = append(errors, fmt.Sprintf("%s must be at most %v chars", path, max))
            }
        }
    }

    if t == "object" {
        if required, ok := schema["required"].([]any); ok {
            for _, req := range required {
                if key, ok := req.(string); ok {
                    if _, exists := val.(map[string]any)[key]; !exists {
                        errors = append(errors, fmt.Sprintf("missing required %s", key))
                    }
                }
            }
        }
        if props, ok := schema["properties"].(map[string]any); ok {
            if m, ok := val.(map[string]any); ok {
                for k, v := range m {
                    if ps, ok := props[k].(map[string]any); ok {
                        errors = append(errors, validate(v, ps, path+"."+k)...)
                    }
                }
            }
        }
    }

    if t == "array" {
        if items, ok := schema["items"].(map[string]any); ok {
            if arr, ok := val.([]any); ok {
                for i, item := range arr {
                    errors = append(errors, validate(item, items, fmt.Sprintf("%s[%d]", path, i))...)
                }
            }
        }
    }

    return errors
}

func typeMatches(val any, t string) bool {
    switch t {
    case "string":
        _, ok := val.(string)
        return ok
    case "integer":
        switch val.(type) {
        case int, int64, int32, float64, float32:
            return true
        default:
            return false
        }
    case "number":
        switch val.(type) {
        case int, int64, int32, float64, float32:
            return true
        default:
            return false
        }
    case "boolean":
        _, ok := val.(bool)
        return ok
    case "array":
        _, ok := val.([]any)
        return ok
    case "object":
        _, ok := val.(map[string]any)
        return ok
    default:
        return true
    }
}

func asFloat(val any) float64 {
    switch v := val.(type) {
    case float64:
        return v
    case float32:
        return float64(v)
    case int:
        return float64(v)
    case int64:
        return float64(v)
    case int32:
        return float64(v)
    default:
        return 0
    }
}
