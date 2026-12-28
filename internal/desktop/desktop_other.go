//go:build !linux

package desktop

// EnsureDesktopEntry is a no-op on platforms that use native app bundles or
// executable resources instead of XDG desktop entries.
func EnsureDesktopEntry(string, string, string, []byte, string) error {
	return nil
}
