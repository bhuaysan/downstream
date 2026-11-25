// Package postproc verifies, repairs, extracts, cleans up and moves a
// downloaded job (docs/postproc.md). It calls par2, unrar and 7z with
// exec.CommandContext and an argument list (docs/specs/external-tools.md),
// never through a shell.
//
// The engine owns the job: it keeps it in the queue, saves and publishes
// every state change through the Reporter it passes to Process, and
// finishes the job from the returned Outcome. postproc never writes job
// state and does not import the engine. It needs only the small Reporter
// and Store interfaces defined here.
//
// Everything postproc reads from the job directory is untrusted: par2
// files, archive entries, file names. Extraction goes into the job's
// _unpack folder, and every pass is followed by a check that removes
// links and special files and enforces the size and entry caps.
package postproc
