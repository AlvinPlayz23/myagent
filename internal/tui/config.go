package tui

import (
	"github.com/AlvinPlayz23/myagent/internal/config"
	"github.com/AlvinPlayz23/myagent/internal/llm"
)

// configurePersistedSettings uses the startup snapshot only for display.
// Each save merges its setting into the current on-disk config instead.
func (m *model) configurePersistedSettings(persisted *config.Config) {
	if persisted == nil {
		return
	}
	m.welcomeStyle = normalizeWelcomeStyle(persisted.WelcomeStyle)
	m.saveWelcomeStyle = func(style welcomeStyle) error {
		return config.Update(func(cfg *config.Config) error {
			cfg.WelcomeStyle = string(style)
			return nil
		})
	}
	m.composerPlace = normalizeComposerPlace(persisted.ComposerPlace)
	m.saveComposerPlace = func(place composerPlace) error {
		return config.Update(func(cfg *config.Config) error {
			cfg.ComposerPlace = string(place)
			return nil
		})
	}
	m.promptStyle = normalizePromptStyle(persisted.PromptStyle)
	m.themeName = normalizeThemeName(persisted.Theme)
	m.toolDisplay = normalizeToolDisplay(persisted.ToolDisplay)
	if m.transcript != nil {
		m.transcript.setDensity(m.toolDisplay)
	}
	m.saveToolDisplay = func(value toolDensity) error {
		return config.Update(func(cfg *config.Config) error {
			cfg.ToolDisplay = string(value)
			return nil
		})
	}
	m.animations = persisted.AnimationsEnabled()
	if m.transcript != nil {
		m.transcript.setAnimations(m.animations)
	}
	m.saveAnimations = func(on bool) error {
		return config.Update(func(cfg *config.Config) error {
			cfg.Animations = &on
			return nil
		})
	}
	m.userAlign = normalizeUserAlign(persisted.UserAlign)
	if m.transcript != nil {
		m.transcript.setUserAlign(m.userAlign)
	}
	m.saveUserAlign = func(align userAlign) error {
		return config.Update(func(cfg *config.Config) error {
			cfg.UserAlign = string(align)
			return nil
		})
	}
	m.loader = normalizeLoaderStyle(persisted.LoaderStyle)
	m.saveLoader = func(style loaderStyle) error {
		return config.Update(func(cfg *config.Config) error {
			cfg.LoaderStyle = string(style)
			return nil
		})
	}
	if m.th != nil {
		m.setTheme(m.themeName)
	}
	m.savePromptStyle = func(style promptStyle) error {
		return config.Update(func(cfg *config.Config) error {
			cfg.PromptStyle = string(style)
			return nil
		})
	}
	if parsed, err := llm.ParseEffort(persisted.DefaultEffort); err == nil {
		m.defaultEffort = parsed
	}
	m.saveTheme = func(name string) error {
		return config.Update(func(cfg *config.Config) error { cfg.Theme = normalizeThemeName(name); return nil })
	}
	m.saveDefaultEffort = func(effort llm.Effort) error {
		return config.Update(func(cfg *config.Config) error {
			cfg.DefaultEffort = string(effort)
			return nil
		})
	}
	m.globalDisabledTools = append([]string(nil), persisted.DisabledTools...)
	m.disabledTools = append([]string(nil), persisted.DisabledTools...)
	m.saveDisabledTools = func(disabled []string) error {
		return config.Update(func(cfg *config.Config) error {
			cfg.DisabledTools = append([]string(nil), disabled...)
			return nil
		})
	}
}
