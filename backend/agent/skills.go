package agent

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

func defaultBuiltinSkillsDir() string {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return filepath.Join(".", "skills")
	}
	base := filepath.Dir(file)

	repoSkills := filepath.Join(base, "..", "..", "toybot", "skills")
	if pathExists(repoSkills) {
		return repoSkills
	}

	goSkills := filepath.Join(base, "..", "skills")
	if pathExists(goSkills) {
		return goSkills
	}

	return goSkills
}

type SkillInfo struct {
	Name   string
	Path   string
	Source string
}

type SkillsLoader struct {
	Workspace       string
	WorkspaceSkills string
	BuiltinSkills   string
}

func NewSkillsLoader(workspace string, builtinDir string) *SkillsLoader {
	wsSkills := filepath.Join(workspace, "skills")
	if builtinDir == "" {
		builtinDir = defaultBuiltinSkillsDir()
	}
	return &SkillsLoader{
		Workspace:       workspace,
		WorkspaceSkills: wsSkills,
		BuiltinSkills:   builtinDir,
	}
}

func (s *SkillsLoader) ListSkills(filterUnavailable bool) []SkillInfo {
	skills := []SkillInfo{}

	if entries, err := os.ReadDir(s.WorkspaceSkills); err == nil {
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			path := filepath.Join(s.WorkspaceSkills, entry.Name(), "SKILL.md")
			if _, err := os.Stat(path); err == nil {
				skills = append(skills, SkillInfo{Name: entry.Name(), Path: path, Source: "workspace"})
			}
		}
	}

	if entries, err := os.ReadDir(s.BuiltinSkills); err == nil {
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			exists := false
			for _, k := range skills {
				if k.Name == entry.Name() {
					exists = true
					break
				}
			}
			if exists {
				continue
			}
			path := filepath.Join(s.BuiltinSkills, entry.Name(), "SKILL.md")
			if _, err := os.Stat(path); err == nil {
				skills = append(skills, SkillInfo{Name: entry.Name(), Path: path, Source: "builtin"})
			}
		}
	}

	if filterUnavailable {
		filtered := []SkillInfo{}
		for _, skill := range skills {
			meta := s.getSkillMeta(skill.Name)
			if s.checkRequirements(meta) {
				filtered = append(filtered, skill)
			}
		}
		return filtered
	}

	return skills
}

func (s *SkillsLoader) LoadSkill(name string) string {
	ws := filepath.Join(s.WorkspaceSkills, name, "SKILL.md")
	if data, err := os.ReadFile(ws); err == nil {
		return string(data)
	}
	builtin := filepath.Join(s.BuiltinSkills, name, "SKILL.md")
	if data, err := os.ReadFile(builtin); err == nil {
		return string(data)
	}
	return ""
}

func (s *SkillsLoader) LoadSkillsForContext(skillNames []string) string {
	parts := []string{}
	for _, name := range skillNames {
		content := s.LoadSkill(name)
		if content == "" {
			continue
		}
		content = stripFrontmatter(content)
		parts = append(parts, "### Skill: "+name+"\n\n"+content)
	}
	return strings.Join(parts, "\n\n---\n\n")
}

func (s *SkillsLoader) BuildSkillsSummary() string {
	skills := s.ListSkills(false)
	if len(skills) == 0 {
		return ""
	}

	lines := []string{"<skills>"}
	for _, skill := range skills {
		desc := s.getSkillDescription(skill.Name)
		meta := s.getSkillMeta(skill.Name)
		available := s.checkRequirements(meta)
		lines = append(lines, "  <skill available=\""+strings.ToLower(boolString(available))+"\">")
		lines = append(lines, "    <name>"+escapeXML(skill.Name)+"</name>")
		lines = append(lines, "    <description>"+escapeXML(desc)+"</description>")
		lines = append(lines, "    <location>"+skill.Path+"</location>")
		if !available {
			missing := s.getMissingRequirements(meta)
			if missing != "" {
				lines = append(lines, "    <requires>"+escapeXML(missing)+"</requires>")
			}
		}
		lines = append(lines, "  </skill>")
	}
	lines = append(lines, "</skills>")

	return strings.Join(lines, "\n")
}

func (s *SkillsLoader) GetAlwaysSkills() []string {
	out := []string{}
	for _, skill := range s.ListSkills(true) {
		meta := s.getSkillMeta(skill.Name)
		if v, ok := meta["always"].(bool); ok && v {
			out = append(out, skill.Name)
		}
	}
	return out
}

func (s *SkillsLoader) getSkillMetadata(name string) map[string]string {
	content := s.LoadSkill(name)
	if content == "" {
		return nil
	}
	if !strings.HasPrefix(content, "---") {
		return nil
	}
	re := regexp.MustCompile(`(?s)^---\n(.*?)\n---`)
	match := re.FindStringSubmatch(content)
	if len(match) < 2 {
		return nil
	}
	metadata := map[string]string{}
	for _, line := range strings.Split(match[1], "\n") {
		parts := strings.SplitN(line, ":", 2)
		if len(parts) == 2 {
			metadata[strings.TrimSpace(parts[0])] = strings.Trim(strings.TrimSpace(parts[1]), "\"'")
		}
	}
	return metadata
}

func (s *SkillsLoader) getSkillDescription(name string) string {
	meta := s.getSkillMetadata(name)
	if meta == nil {
		return name
	}
	if desc, ok := meta["description"]; ok && desc != "" {
		return desc
	}
	return name
}

func (s *SkillsLoader) getSkillMeta(name string) map[string]any {
	meta := s.getSkillMetadata(name)
	if meta == nil {
		return map[string]any{}
	}
	raw := meta["metadata"]
	if raw == "" {
		return map[string]any{}
	}
	return parsetoybotMetadata(raw)
}

func (s *SkillsLoader) checkRequirements(meta map[string]any) bool {
	req, _ := meta["requires"].(map[string]any)
	if req == nil {
		return true
	}
	if bins, ok := req["bins"].([]any); ok {
		for _, b := range bins {
			if bin, ok := b.(string); ok {
				if _, err := exec.LookPath(bin); err != nil {
					return false
				}
			}
		}
	}
	if envs, ok := req["env"].([]any); ok {
		for _, e := range envs {
			if name, ok := e.(string); ok {
				if os.Getenv(name) == "" {
					return false
				}
			}
		}
	}
	return true
}

func (s *SkillsLoader) getMissingRequirements(meta map[string]any) string {
	missing := []string{}
	req, _ := meta["requires"].(map[string]any)
	if req == nil {
		return ""
	}
	if bins, ok := req["bins"].([]any); ok {
		for _, b := range bins {
			if bin, ok := b.(string); ok {
				if _, err := exec.LookPath(bin); err != nil {
					missing = append(missing, "CLI: "+bin)
				}
			}
		}
	}
	if envs, ok := req["env"].([]any); ok {
		for _, e := range envs {
			if name, ok := e.(string); ok {
				if os.Getenv(name) == "" {
					missing = append(missing, "ENV: "+name)
				}
			}
		}
	}
	return strings.Join(missing, ", ")
}

func parsetoybotMetadata(raw string) map[string]any {
	var data map[string]any
	if err := json.Unmarshal([]byte(raw), &data); err != nil {
		return map[string]any{}
	}
	if n, ok := data["toybot"].(map[string]any); ok {
		return n
	}
	return data
}

func stripFrontmatter(content string) string {
	if strings.HasPrefix(content, "---") {
		re := regexp.MustCompile(`(?s)^---\n.*?\n---\n`)
		return strings.TrimSpace(re.ReplaceAllString(content, ""))
	}
	return content
}

func escapeXML(s string) string {
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, "<", "&lt;")
	s = strings.ReplaceAll(s, ">", "&gt;")
	return s
}

func boolString(v bool) string {
	if v {
		return "true"
	}
	return "false"
}

func pathExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
