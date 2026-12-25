// Package resources embeds the daemon's prebuilt web interface.
package resources

import "embed"

// UI contains only the static files shipped with the validator.
//
//go:embed ui
var UI embed.FS
