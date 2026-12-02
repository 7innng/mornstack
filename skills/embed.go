// Package skills embeds the Mornstack external AI Skill bundle so the desktop
// app can install it for Claude Code, Codex, Antigravity, or custom agent homes.
package skills

import (
	"embed"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/7innng/mornstack/internal/model"
)

//go:embed all:mornstack
var Bundle embed.FS

// TargetDir resolves the installation path for a well-known external AI tool.
func TargetDir(target string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	switch strings.ToLower(strings.TrimSpace(target)) {
	case "claude", "claude-code":
		return filepath.Join(home, ".claude", "skills", "mornstack"), nil
	case "codex":
		return filepath.Join(home, ".codex", "skills", "mornstack"), nil
	case "antigravity", "agy":
		return filepath.Join(home, ".gemini", "antigravity", "skills", "mornstack"), nil
	case "agents":
		return filepath.Join(home, ".agents", "skills", "mornstack"), nil
	default:
		return "", model.NewError(model.InvalidInput, "不支持的 Skill 安装目标。")
	}
}

// Install writes the embedded mornstack Skill into the target directory.
func Install(target string) (model.SkillInstallResult, error) {
	destRoot, err := TargetDir(target)
	if err != nil {
		return model.SkillInstallResult{}, err
	}
	if err := InstallToDir(destRoot); err != nil {
		return model.SkillInstallResult{}, err
	}
	return model.SkillInstallResult{
		Target: strings.ToLower(strings.TrimSpace(target)),
		Path:   destRoot,
	}, nil
}

// InstallToDir copies the embedded mornstack Skill files into destRoot.
func InstallToDir(destRoot string) error {
	if err := os.MkdirAll(destRoot, 0755); err != nil {
		return err
	}
	return fs.WalkDir(Bundle, "mornstack", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(path, "mornstack")
		rel = strings.TrimPrefix(rel, "/")
		if rel == "" {
			return nil
		}
		target := filepath.Join(destRoot, filepath.FromSlash(rel))
		if d.IsDir() {
			return os.MkdirAll(target, 0755)
		}
		data, err := Bundle.ReadFile(path)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
			return err
		}
		perm := os.FileMode(0644)
		if strings.HasSuffix(target, ".py") || strings.HasSuffix(target, ".sh") {
			perm = 0755
		}
		return os.WriteFile(target, data, perm)
	})
}

// BuildUniversalInstallPrompt ensures the bundled Skill files exist under
// <dataDir>/skills/mornstack and returns a ready-to-paste installation prompt
// for any AI tool (Cursor, Windsurf, OpenCode, Cline, Trae, etc.).
func BuildUniversalInstallPrompt(dataDir string) (string, error) {
	if strings.TrimSpace(dataDir) == "" {
		return "", model.NewError(model.InvalidInput, "数据目录未初始化。")
	}
	skillDir := filepath.Join(dataDir, "skills", "mornstack")
	if err := InstallToDir(skillDir); err != nil {
		return "", err
	}
	skillDoc := filepath.Join(skillDir, "SKILL.md")
	scriptPath := filepath.Join(skillDir, "scripts", "mornstack.py")
	pyCmd := "python3"
	if runtime.GOOS == "windows" {
		pyCmd = "python"
	}
	return fmt.Sprintf(`请帮我安装并配置本地的 Mornstack AI Skill，以后我可以直接让你读取 Mornstack 里的待办、原文、截图和规划，并按 #n 标记完成（支持项目 PR 模式校验）。

本地 Skill 源文件已导出到：
- 目录：%s
- 说明文档：%s
- 控制脚本：%s（仅依赖 Python 3 标准库，跨平台零依赖）

请按以下两步完成安装并验证：
1. 按你当前所属 AI 工具的规范完成安装（二选一）：
   - 若支持 Agent Skills 目录（如 Cursor 的 ~/.cursor/skills/、通用标准 ~/.agents/skills/、Windsurf/Trae/OpenCode 等全局或项目 skills 目录），请将整个 %s 目录复制到对应的 skills 目录下，命名为 mornstack/。
   - 若使用自定义规则/提示词文件（如 .cursorrules、.windsurfrules、AGENTS.md、CLAUDE.md 等），请先阅读 %s，并将使用规则写入你的持久化配置中，直接通过 %s "%s" <command> 调用。
2. 安装完成后立刻运行以下命令做连通测试，并告诉我安装到了哪里以及检测到的项目列表：
   %s "%s" projects

使用约定：开始做某条 #n 任务前先运行 show <n> 读取完整规划、原文和截图路径；若该项目开启了 PR 模式，标记完成时必须同时传入 --pr 和 --note。`,
		skillDir, skillDoc, scriptPath, skillDir, skillDoc, pyCmd, scriptPath, pyCmd, scriptPath), nil
}
