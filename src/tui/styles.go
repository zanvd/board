package tui

import (
	"image/color"

	"charm.land/bubbles/v2/help"
	"charm.land/lipgloss/v2"
)

// styles holds every style of the UI. It is rebuilt when the terminal reports its background color, and screens
// read it through a shared pointer, so they pick up the change.
type styles struct {
	isDark bool

	appName   lipgloss.Style
	crumb     lipgloss.Style
	tab       lipgloss.Style
	tabActive lipgloss.Style
	tabDimmed lipgloss.Style

	title    lipgloss.Style
	muted    lipgloss.Style
	selected lipgloss.Style // the row under the cursor in a list
	value    lipgloss.Style // a setting's current value
	errMsg   lipgloss.Style
	status   lipgloss.Style
	banner   lipgloss.Style

	colHeader         lipgloss.Style
	colHeaderSelected lipgloss.Style
	colRule           lipgloss.Style
	addButton         lipgloss.Style
	card              lipgloss.Style
	cardSelected      lipgloss.Style
	cardID            lipgloss.Style
	cardIDSelected    lipgloss.Style

	dialog         lipgloss.Style
	label          lipgloss.Style
	labelFocused   lipgloss.Style
	button         lipgloss.Style
	buttonFocused  lipgloss.Style
	option         lipgloss.Style
	optionSelected lipgloss.Style

	help help.Styles
}

func newStyles(isDark bool) styles {
	ld := lipgloss.LightDark(isDark)
	accent := ld(lipgloss.Color("#047857"), lipgloss.Color("#34D399"))
	onAccent := ld(lipgloss.Color("#FFFFFF"), lipgloss.Color("#1A1A1A"))
	text := ld(lipgloss.Color("#1A1A1A"), lipgloss.Color("#E6E6E6"))
	subtle := ld(lipgloss.Color("#6B6B6B"), lipgloss.Color("#8A8A8A"))
	faint := ld(lipgloss.Color("#B0B0B0"), lipgloss.Color("#4A4A4A"))
	red := ld(lipgloss.Color("#C62828"), lipgloss.Color("#FF6B6B"))
	green := ld(lipgloss.Color("#2E7D32"), lipgloss.Color("#7CD992"))
	bannerBg := ld(lipgloss.Color("#FFF3C4"), lipgloss.Color("#4A3F00"))
	// Brighter than subtle on dark backgrounds so the help stays readable on lighter dark themes (e.g. #282828).
	helpDesc := ld(lipgloss.Color("#6B6B6B"), lipgloss.Color("#A0A0A0"))

	base := lipgloss.NewStyle().Foreground(text)
	chip := lipgloss.NewStyle().Padding(0, 1)
	cardBox := base.Border(lipgloss.RoundedBorder()).Padding(0, 1)

	return styles{
		isDark: isDark,

		appName:   lipgloss.NewStyle().Bold(true).Foreground(accent),
		crumb:     lipgloss.NewStyle().Foreground(subtle),
		tab:       chip.Foreground(text),
		tabActive: chip.Bold(true).Foreground(onAccent).Background(accent),
		tabDimmed: chip.Foreground(faint),

		title:    base.Bold(true),
		muted:    lipgloss.NewStyle().Foreground(subtle),
		selected: lipgloss.NewStyle().Bold(true).Foreground(accent),
		value:    lipgloss.NewStyle().Foreground(text),
		errMsg:   lipgloss.NewStyle().Foreground(red),
		status:   lipgloss.NewStyle().Foreground(green),
		banner:   lipgloss.NewStyle().Foreground(text).Background(bannerBg).Padding(0, 1),

		colHeader:         base.Bold(true),
		colHeaderSelected: lipgloss.NewStyle().Bold(true).Foreground(accent),
		colRule:           lipgloss.NewStyle().Foreground(faint),
		addButton:         lipgloss.NewStyle().Bold(true).Foreground(accent),
		card:              cardBox.BorderForeground(faint),
		cardSelected:      cardBox.BorderForeground(accent),
		cardID:            lipgloss.NewStyle().Foreground(subtle),
		cardIDSelected:    lipgloss.NewStyle().Bold(true).Foreground(accent),

		dialog: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(accent).
			Padding(0, 1),
		label:          lipgloss.NewStyle().Foreground(subtle),
		labelFocused:   lipgloss.NewStyle().Bold(true).Foreground(accent),
		button:         chip.Foreground(text).Background(faint),
		buttonFocused:  chip.Bold(true).Foreground(onAccent).Background(accent),
		option:         chip.Foreground(subtle),
		optionSelected: chip.Bold(true).Foreground(onAccent).Background(accent),

		help: helpStyles(text, helpDesc, faint),
	}
}

// helpStyles colors the key help from the app's palette. The Bubbles defaults are too faint to read, especially on a
// dark background.
func helpStyles(text, subtle, faint color.Color) help.Styles {
	key := lipgloss.NewStyle().Bold(true).Foreground(text)
	desc := lipgloss.NewStyle().Foreground(subtle)
	sep := lipgloss.NewStyle().Foreground(faint)
	return help.Styles{
		ShortKey:       key,
		ShortDesc:      desc,
		ShortSeparator: sep,
		Ellipsis:       sep,
		FullKey:        key,
		FullDesc:       desc,
		FullSeparator:  sep,
	}
}
