package alert

import (
	"fmt"
	"net/url"
)

// From https://docs.discord.com/developers/components/reference.
const (
	componentsV2 = 1 << 15

	typeActionRow = 1
	typeButton    = 2
	typeText      = 10
	typeContainer = 17

	// A webhook that doesn't belong to a Discord app can only send link buttons.
	styleLink = 5

	colorOpen   = 0xf5a524
	colorHidden = 0xe5484d
)

type component struct {
	Type        int         `json:"type"`
	Content     string      `json:"content,omitempty"`
	AccentColor int         `json:"accent_color,omitempty"`
	Style       int         `json:"style,omitempty"`
	Label       string      `json:"label,omitempty"`
	URL         string      `json:"url,omitempty"`
	Components  []component `json:"components,omitempty"`
}

// withComponents makes Discord accept components, which it otherwise ignores.
func withComponents(webhook string) string {
	u, err := url.Parse(webhook)
	if err != nil {
		return webhook
	}

	q := u.Query()
	q.Set("with_components", "true")
	u.RawQuery = q.Encode()
	return u.String()
}

func discordMessage(r Report, pasteURL, reportsURL string) any {
	color := colorOpen
	text := fmt.Sprintf("### New report\n**Reason:** %s\n**Paste:** `%s`", r.Reason, r.PasteID)
	if r.Open > 1 {
		text += fmt.Sprintf("\n**Open reports:** %d", r.Open)
	}

	if r.Hidden {
		color = colorHidden
		text += "\n-# This paste is hidden until an admin checks it."
	}

	return map[string]any{
		"flags": componentsV2,
		"components": []component{
			{
				Type:        typeContainer,
				AccentColor: color,
				Components: []component{
					{
						Type:    typeText,
						Content: text,
					},
					{
						Type: typeActionRow,
						Components: []component{
							linkButton("Review paste", pasteURL),
							linkButton("All reports", reportsURL),
						},
					},
				},
			},
		},
	}
}

func linkButton(label, link string) component {
	return component{
		Type:  typeButton,
		Style: styleLink,
		Label: label,
		URL:   link,
	}
}
