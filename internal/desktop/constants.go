package desktop

// ApplicationID is the shared desktop application identity used by the tray
// supervisor, the Wails GUI child, desktop entries and taskbar grouping.
const ApplicationID = "io.github.thefranconiancoder.tachograph"

// Command line flags and environment variables shared by the tray supervisor
// and the Wails GUI child process.
const (
	GUIFlag = "--gui"
	TrayEnv = "TACHOGRAPH_TRAY"
)
