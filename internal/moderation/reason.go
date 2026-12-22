package moderation

const (
	ChildSafety = "child_safety"
	// Other needs an explanation when an admin hides a paste.
	Other = "other"
)

type Reason struct {
	Value string
	Label string
	Hint  string
}

var Reasons = []Reason{
	{
		Value: ChildSafety,
		Label: "Child safety",
		Hint:  "Sexual or abusive content involving a minor. The paste is hidden right away.",
	},
	{
		Value: "intimate_images",
		Label: "Intimate images",
		Hint:  "Shared without the person's consent. Add how to reach you below.",
	},
	{
		Value: "malware",
		Label: "Malware or phishing",
		Hint:  "Harmful code, or a page that tricks people",
	},
	{
		Value: "personal_information",
		Label: "Personal information",
		Hint:  "Someone's address, phone number or other private details",
	},
	{
		Value: "credentials",
		Label: "Passwords or keys",
		Hint:  "Leaked logins, tokens or secrets",
	},
	{
		Value: "spam",
		Label: "Spam",
		Hint:  "Ads, or the same thing posted over and over",
	},
	{
		Value: Other,
		Label: "Something else",
		Hint:  "Tell us what's wrong below",
	},
}

func ReasonLabel(value string) string {
	for _, r := range Reasons {
		if r.Value == value {
			return r.Label
		}
	}

	return value
}

func ValidReason(value string) bool {
	for _, r := range Reasons {
		if r.Value == value {
			return true
		}
	}

	return false
}
