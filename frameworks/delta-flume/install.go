// Package deltaflume puts install.sh into the program, so that an update goes
// the same way as the first install.
package deltaflume

import _ "embed"

// Installer is a script for sh. It installs the newest release, or updates to it.
//
//go:embed install.sh
var Installer string
