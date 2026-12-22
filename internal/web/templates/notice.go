package templates

// ViewNotice selects the banner shown above a paste.
type ViewNotice int

const (
	// NoticeNone is an ordinary paste.
	NoticeNone ViewNotice = iota
	// NoticeBurnOwner is the creator looking at their own burn-after-read paste,
	// which doesn't burn it.
	NoticeBurnOwner
	// NoticeBurned is a reader who just confirmed; the paste is already deleted.
	NoticeBurned
	// NoticeAdmin is an admin looking at any paste, which never counts as a view.
	NoticeAdmin
)
