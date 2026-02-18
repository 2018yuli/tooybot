package tools

import "strings"

type Registry struct {
    tools map[string]Tool
}

func NewRegistry() *Registry {
    return &Registry{tools: map[string]Tool{}}
}

func (r *Registry) Register(tool Tool) {
    r.tools[tool.Name()] = tool
}

func (r *Registry) Unregister(name string) {
    delete(r.tools, name)
}

func (r *Registry) Get(name string) Tool {
    return r.tools[name]
}

func (r *Registry) Has(name string) bool {
    _, ok := r.tools[name]
    return ok
}

func (r *Registry) Definitions() []map[string]any {
    defs := make([]map[string]any, 0, len(r.tools))
    for _, tool := range r.tools {
        defs = append(defs, map[string]any{
            "type": "function",
            "function": map[string]any{
                "name":        tool.Name(),
                "description": tool.Description(),
                "parameters":  tool.Parameters(),
            },
        })
    }
    return defs
}

func (r *Registry) Execute(name string, params map[string]any) (string, error) {
    tool := r.tools[name]
    if tool == nil {
        return "Error: tool not found", nil
    }
    if errors := ValidateParams(tool.Parameters(), params); len(errors) > 0 {
        return "Error: invalid parameters: " + strings.Join(errors, "; "), nil
    }
    return tool.Execute(params)
}

func (r *Registry) Names() []string {
    out := make([]string, 0, len(r.tools))
    for name := range r.tools {
        out = append(out, name)
    }
    return out
}
