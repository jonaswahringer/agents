package wall

import (
	"fmt"
	"path/filepath"
	"strings"
)

// sandbox is the sandbox that comes with macOS. In its rules, a later line
// counts more than an earlier one.
func (w Wall) sandbox(string) ([]string, error) {
	return []string{"/usr/bin/sandbox-exec", "-p", w.rules()}, nil
}

// base allows what every program needs. What is not in it is refused, above all
// the services that would start a program outside the sandbox, or have logins.
const base = `(version 1)
(deny default)
(allow process-exec process-fork)
(allow process-info* signal mach-priv-task-port (target same-sandbox))
(allow sysctl-read)
(allow user-preference-read)
(allow pseudo-tty)
(allow ipc-posix-shm* ipc-posix-sem*)
(allow mach-lookup
  (global-name "com.apple.bsd.dirhelper")
  (global-name "com.apple.logd")
  (global-name "com.apple.system.logger")
  (global-name "com.apple.system.notification_center")
  (global-name "com.apple.system.opendirectoryd.libinfo")
  (global-name "com.apple.system.opendirectoryd.membership"))
(allow file-read*)
`

func (w Wall) rules() string {
	var b strings.Builder
	b.WriteString(base)
	rule := func(what string, folders []string) {
		for _, folder := range folders {
			// The rules go by the real path of a file.
			if real, err := filepath.EvalSymlinks(folder); err == nil {
				folder = real
			}
			fmt.Fprintf(&b, "(%s (subpath %s))\n", what, quote(folder))
		}
	}
	rule("deny file-read*", w.Closed)
	// Programs look at the folders on the way to a file they may read. This
	// shows that a file is there, and not what is in it.
	b.WriteString("(allow file-read-metadata)\n")
	rule("allow file-read*", w.Open)
	rule("allow file-write*", w.Writable)
	b.WriteString(`(allow file-write* file-ioctl (literal "/dev/null") (literal "/dev/zero") (literal "/dev/tty") (literal "/dev/ptmx") (subpath "/dev/fd"))` + "\n")
	return b.String()
}

// quote writes a path as the rules want it.
func quote(path string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(path) + `"`
}
