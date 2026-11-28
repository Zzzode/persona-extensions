package voice

import "time"

// A call's archive (#13249) is not written by this version of the package. The built-in writes one Markdown file of
// every call into archive_dir on archive_machine through the hub's POST /api/v1/machines/{mid}/files/write, a route
// no extension scope opens (#17851): the package is to deliver it through the hub's create-only file delivery, which
// comes with version 1.1.0. Until then:
//   - the settings archive_machine and archive_dir stay in the form, so they survive an upgrade and a rollback;
//   - a hub whose built-in has archive_machine set is not offered the upgrade and keeps the built-in;
//   - a package installed fresh with archive_machine set logs that it writes no archive (Run), and keeps nothing.
//
// The calls into it (session.go, session_lines.go) are the built-in's as they are; here they do nothing.

// keptLine is a finished line of the call's archive (none is kept).
type keptLine struct {
	role, text string
	at         time.Time
}

// callArchive is what one call's file is made of (never made here).
type callArchive struct{}

// keep would add a finished line to the call's archive: nothing is kept.
func (c *conversation) keep(role, text string, at time.Time) {}

// archive is what the call kept for its file: nil, there is nothing to write.
func (c *conversation) archive() *callArchive { return nil }

// startArchive would write a call's file: archive never makes one.
func (pl *Plugin) startArchive(*callArchive) {}
