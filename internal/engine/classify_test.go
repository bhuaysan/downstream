package engine

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"syscall"
	"testing"

	"downstream/internal/nntp"
	"downstream/internal/yenc"
)

// outcomeName names an outcome in failure messages. It is a function,
// not a String method, so the implementation is free to add one.
func outcomeName(o outcome) string {
	switch o {
	case outcomeDone:
		return "done"
	case outcomeMiss:
		return "miss"
	case outcomeRetry:
		return "retry"
	case outcomeServerDown:
		return "server-down"
	case outcomeDiskFull:
		return "disk-full"
	}
	return fmt.Sprintf("outcome(%d)", int(o))
}

// worker.go classifyFetch and the outcome docs; doc.go "Failover" for
// cancellation; nntp.md "Error codes that matter".
func TestClassifyFetch(t *testing.T) {
	live := context.Background()
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()

	dialErr := &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED}
	// What nntp.Pool returns when its own dial timeout (Config.ReadTimeout)
	// fires while the caller's context is still live (ROADMAP M2,
	// doc.go "Failover").
	dialTimeout := fmt.Errorf("nntp: dial news.example.com:563: %w", context.DeadlineExceeded)
	enospc := fmt.Errorf("write segment 3: %w", &fs.PathError{Op: "write", Path: "f.bin", Err: syscall.ENOSPC})

	tests := []struct {
		name string
		ctx  context.Context
		err  error
		want outcome
	}{
		// outcomeMiss: "the server does not have a usable copy (430 ...)".
		{"430 sentinel", live, nntp.ErrNoSuchArticle, outcomeMiss},
		{"430 sentinel wrapped", live, fmt.Errorf("fetch <a@b>: %w", nntp.ErrNoSuchArticle), outcomeMiss},
		{"430 response error", live, &nntp.ResponseError{Code: 430, Msg: "no such article"}, outcomeMiss},
		{"430 response error wrapped", live, fmt.Errorf("fetch: %w", &nntp.ResponseError{Code: 430}), outcomeMiss},
		// outcomeMiss: "a size beyond the file's cap"; the body exceeded
		// nntp.MaxBodySize, so this server's copy is unusable.
		{"body too large", live, fmt.Errorf("fetch: %w", nntp.ErrBodyTooLarge), outcomeMiss},
		// Interpretation (nntp.md: 500/501 are "Bug on our side; log and
		// fail the request"): the request fails on this server, which is a
		// miss, not a transient error to retry forever and not a reason to
		// stop using the server. A malformed message-id from an NZB can
		// cause it.
		{"500 unknown command", live, &nntp.ResponseError{Code: 500, Msg: "what?"}, outcomeMiss},
		{"501 syntax error", live, fmt.Errorf("fetch: %w", &nntp.ResponseError{Code: 501, Msg: "bad message-id"}), outcomeMiss},
		// outcomeMiss: "a part that does not fit the file"; classifyFetch:
		// "Write errors pass through it too".
		{"part does not fit the file", live, fmt.Errorf("write seg 3: %w", errBadPart), outcomeMiss},

		// outcomeServerDown: "nntp.ErrAuthFailed, ErrInsecureAuth, and
		// ErrAuthRequired that survived the pool's own re-login".
		{"auth failed", live, nntp.ErrAuthFailed, outcomeServerDown},
		{"auth failed 481", live, fmt.Errorf("dial: %w", &nntp.ResponseError{Code: 481}), outcomeServerDown},
		{"auth failed 482", live, &nntp.ResponseError{Code: 482}, outcomeServerDown},
		{"insecure auth", live, fmt.Errorf("dial: %w", nntp.ErrInsecureAuth), outcomeServerDown},
		// worker.go outcomeServerDown: "ErrServiceUnavailable (502) is
		// transient (outcomeRetry): providers send it at the connection
		// limit" (doc.go "Failover", nntp.md "Real-world quirks").
		{"service unavailable", live, nntp.ErrServiceUnavailable, outcomeRetry},
		{"service unavailable wrapped", live, fmt.Errorf("dial: %w", nntp.ErrServiceUnavailable), outcomeRetry},
		{"service unavailable 502", live, &nntp.ResponseError{Code: 502}, outcomeRetry},
		// worker.go outcomeServerDown: "ErrAuthRequired that survived the
		// pool's own re-login".
		{"auth required", live, fmt.Errorf("fetch: %w", nntp.ErrAuthRequired), outcomeServerDown},
		{"auth required 480", live, &nntp.ResponseError{Code: 480}, outcomeServerDown},

		// outcomeRetry: "connection lost, dial error, timeout"; "Unknown
		// errors are transient."
		{"connection lost", live, fmt.Errorf("fetch: %w", nntp.ErrConnectionLost), outcomeRetry},
		{"too many connections", live, nntp.ErrTooManyConnections, outcomeRetry},
		{"too many connections 400", live, &nntp.ResponseError{Code: 400}, outcomeRetry},
		{"pool closed", live, nntp.ErrPoolClosed, outcomeRetry},
		{"dial error", live, fmt.Errorf("nntp: dial: %w", dialErr), outcomeRetry},
		{"dial timeout with live context", live, dialTimeout, outcomeRetry},
		{"canceled error with live context", live, fmt.Errorf("x: %w", context.Canceled), outcomeRetry},
		{"unknown error", live, errors.New("something odd"), outcomeRetry},
		{"unknown response code", live, &nntp.ResponseError{Code: 503}, outcomeRetry},

		// "when ctx.Err() is not nil the outcome is outcomeRetry whatever
		// err says".
		{"cancelled ctx with context error", cancelled, context.Canceled, outcomeRetry},
		{"cancelled ctx with 430", cancelled, nntp.ErrNoSuchArticle, outcomeRetry},
		{"cancelled ctx with auth failure", cancelled, nntp.ErrAuthFailed, outcomeRetry},
		{"cancelled ctx with auth required", cancelled, nntp.ErrAuthRequired, outcomeRetry},
		{"cancelled ctx with body too large", cancelled, nntp.ErrBodyTooLarge, outcomeRetry},
		{"cancelled ctx with ENOSPC", cancelled, enospc, outcomeRetry},

		// classifyFetch: "Write errors pass through it too, so an error
		// matching syscall.ENOSPC gives outcomeDiskFull."
		{"ENOSPC wrapped", live, enospc, outcomeDiskFull},
		{"ENOSPC bare", live, syscall.ENOSPC, outcomeDiskFull},
		{"ENOSPC in os.SyscallError", live, os.NewSyscallError("fallocate", syscall.ENOSPC), outcomeDiskFull},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := classifyFetch(tc.ctx, tc.err); got != tc.want {
				t.Errorf("classifyFetch(%v) = %s, want %s", tc.err, outcomeName(got), outcomeName(tc.want))
			}
		})
	}
}

// worker.go classifyPart; yenc.md "Validation": a damaged part is still
// written, par2 repairs it.
func TestClassifyPart(t *testing.T) {
	tests := []struct {
		name        string
		err         error
		want        outcome
		wantDamaged bool
	}{
		{"good part", nil, outcomeDone, false},
		{"crc mismatch", yenc.ErrCRCMismatch, outcomeDone, true},
		{"size mismatch", yenc.ErrSizeMismatch, outcomeDone, true},
		{"truncated", yenc.ErrTruncated, outcomeDone, true},
		{"crc mismatch wrapped", fmt.Errorf("decode <a@b>: %w", yenc.ErrCRCMismatch), outcomeDone, true},
		{"size mismatch wrapped", fmt.Errorf("decode: %w", yenc.ErrSizeMismatch), outcomeDone, true},
		{"truncated wrapped", fmt.Errorf("decode: %w", yenc.ErrTruncated), outcomeDone, true},
		{"no header", yenc.ErrNoHeader, outcomeMiss, false},
		{"invalid header", fmt.Errorf("%w: bad range in =ypart", yenc.ErrInvalidHeader), outcomeMiss, false},
		{"short buffer", yenc.ErrShortBuffer, outcomeMiss, false},
		{"other error", errors.New("boom"), outcomeMiss, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, damaged := classifyPart(tc.err)
			if got != tc.want || damaged != tc.wantDamaged {
				t.Errorf("classifyPart(%v) = (%s, %v), want (%s, %v)", tc.err, outcomeName(got), damaged, outcomeName(tc.want), tc.wantDamaged)
			}
		})
	}
}
