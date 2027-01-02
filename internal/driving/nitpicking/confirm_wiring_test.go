package nitpicking_test

import (
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/pinkhop/nitpicking/internal/core"
)

func TestNitpicking_ChallengeConfirmation_AllGatedCommands(t *testing.T) {
	t.Parallel()

	gatedCommands := []struct {
		name string
		args []string
	}{
		{name: "ticket delete", args: []string{"ticket", "delete", "APP-aaaaaa", "--author", "alice"}},
		{name: "state close-completed", args: []string{"state", "close-completed", "--reason", "done", "--author", "alice"}},
		{name: "claim break", args: []string{"claim", "break", "APP-aaaaaa"}},
		{name: "workspace init", args: []string{"workspace", "init", "APP"}},
		{name: "workspace reset", args: []string{"workspace", "reset"}},
		{name: "workspace fix search_index", args: []string{"workspace", "fix", "search_index", "--author", "alice"}},
		{name: "bundle restore", args: []string{"bundle", "restore", "in.npb"}},
		{name: "bundle merge", args: []string{"bundle", "merge", "in.npb"}},
	}

	for _, tc := range gatedCommands {
		t.Run(tc.name+"/rejects without controlling terminal", func(t *testing.T) {
			t.Parallel()

			// Given
			stub := &stubService{}
			openerCalled := false
			opener := func() (io.Reader, io.Writer, func() error, error) {
				openerCalled = true
				return nil, nil, nil, errors.New("no tty")
			}

			// When
			code, out, errOut := runNPWithOpener(t, stub, nil, opener, tc.args...)

			// Then
			if !openerCalled {
				t.Fatalf("expected terminal opener to be called for %v", tc.args)
			}
			if stub.calledMethod != "" {
				t.Fatalf("expected service not to be called, got %q", stub.calledMethod)
			}
			if code != 2 || out != "" || !strings.Contains(errOut, "controlling terminal") {
				t.Fatalf("expected exit 2 with controlling terminal error, got code=%d out=%q err=%q", code, out, errOut)
			}
		})

		t.Run(tc.name+"/rejects mismatched challenge", func(t *testing.T) {
			t.Parallel()

			// Given
			stub := &stubService{}
			tty := &autoConfirmTTY{replyTransform: func(code string) string {
				if code == "0000" {
					return "1111\n"
				}
				return "0000\n"
			}}

			// When
			code, out, errOut := runNPWithOpener(t, stub, nil, tty.opener(), tc.args...)

			// Then
			if !tty.opened || stub.calledMethod != "" {
				t.Fatalf("opened=%v called=%q; expected prompt without service call", tty.opened, stub.calledMethod)
			}
			if code != 2 || out != "" || !strings.Contains(errOut, "did not match") {
				t.Fatalf("expected exit 2 mismatch error, got code=%d out=%q err=%q", code, out, errOut)
			}
		})

		t.Run(tc.name+"/aborts on EOF", func(t *testing.T) {
			t.Parallel()

			// Given
			stub := &stubService{}
			tty := &autoConfirmTTY{replyTransform: func(string) string { return "" }}

			// When
			code, out, errOut := runNPWithOpener(t, stub, nil, tty.opener(), tc.args...)

			// Then
			if !tty.opened || stub.calledMethod != "" {
				t.Fatalf("opened=%v called=%q; expected prompt without service call", tty.opened, stub.calledMethod)
			}
			if code != 2 || out != "" || !strings.Contains(errOut, "aborted") {
				t.Fatalf("expected exit 2 abort error, got code=%d out=%q err=%q", code, out, errOut)
			}
		})

		t.Run(tc.name+"/proceeds on matching challenge", func(t *testing.T) {
			t.Parallel()

			// Given
			stub := &stubService{
				workspaceInfo: core.WorkspaceInfo{Path: "/work/.np", Prefix: "APP", ReplicaID: "rep-1"},
			}
			tty := &autoConfirmTTY{replyTransform: func(code string) string {
				return "  " + strings.ToLower(code) + " \n"
			}}

			// When
			code, _, errOut := runNPWithOpener(t, stub, nil, tty.opener(), tc.args...)

			// Then
			if !tty.opened || stub.calledMethod == "" || code != 0 || errOut != "" {
				t.Fatalf("opened=%v called=%q code=%d err=%q", tty.opened, stub.calledMethod, code, errOut)
			}
		})

		for _, bypassFlag := range []string{"--yes", "--force", "--non-interactive"} {
			t.Run(tc.name+"/rejects "+bypassFlag+" bypass flag", func(t *testing.T) {
				t.Parallel()

				// Given
				stub := &stubService{}
				openerCalled := false
				opener := func() (io.Reader, io.Writer, func() error, error) {
					openerCalled = true
					return nil, nil, nil, errors.New("should not open tty")
				}
				argv := append(append([]string(nil), tc.args...), bypassFlag)

				// When
				code, out, errOut := runNPWithOpener(t, stub, nil, opener, argv...)

				// Then
				if openerCalled || stub.calledMethod != "" || code != 2 || out != "" || errOut == "" {
					t.Fatalf("expected exit 2 rejecting %s without prompting, got opened=%v called=%q code=%d out=%q err=%q",
						bypassFlag, openerCalled, stub.calledMethod, code, out, errOut)
				}
			})
		}
	}
}

func TestNitpicking_ChallengeConfirmation_ExemptionsAndPrePromptValidation(t *testing.T) {
	t.Parallel()

	t.Run("dry-run and non-gated commands skip terminal opener", func(t *testing.T) {
		t.Parallel()

		exempt := []struct {
			name string
			args []string
		}{
			{name: "state close-completed --dry-run", args: []string{"state", "close-completed", "--reason", "done", "--dry-run", "--author", "alice"}},
			{name: "workspace fix search_index --dry-run", args: []string{"workspace", "fix", "search_index", "--dry-run", "--author", "alice"}},
			{name: "workspace fix local_claims --dry-run", args: []string{"workspace", "fix", "local_claims", "--dry-run", "--author", "alice"}},
			{name: "bundle merge --dry-run", args: []string{"bundle", "merge", "in.npb", "--dry-run"}},
			{name: "workspace fix dangling_parent", args: []string{"workspace", "fix", "dangling_parent", "--author", "alice"}},
			{name: "workspace fix parent_cycle", args: []string{"workspace", "fix", "parent_cycle", "--author", "alice"}},
			{name: "workspace fix depth_exceeded", args: []string{"workspace", "fix", "depth_exceeded", "--author", "alice"}},
			{name: "bundle create", args: []string{"bundle", "create", "out.npb"}},
			{name: "bundle combine", args: []string{"bundle", "combine", "--input", "a.npb", "--output", "out.npb"}},
			{name: "bundle compare", args: []string{"bundle", "compare", "a.npb", "--to-bundle", "b.npb"}},
		}

		for _, tc := range exempt {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				// Given
				stub := &stubService{}
				openerCalled := false
				opener := func() (io.Reader, io.Writer, func() error, error) {
					openerCalled = true
					return nil, nil, nil, errors.New("must not prompt")
				}

				// When
				code, _, errOut := runNPWithOpener(t, stub, nil, opener, tc.args...)

				// Then
				if openerCalled || code != 0 || errOut != "" || stub.calledMethod == "" {
					t.Fatalf("expected %v to succeed without prompting, got opened=%v code=%d called=%q err=%q",
						tc.args, openerCalled, code, stub.calledMethod, errOut)
				}
			})
		}
	})

	t.Run("invalid arguments fail before prompting", func(t *testing.T) {
		t.Parallel()

		invalid := []struct {
			name string
			args []string
		}{
			{name: "ticket delete missing author", args: []string{"ticket", "delete", "APP-aaaaaa"}},
			{name: "ticket delete invalid ticket id", args: []string{"ticket", "delete", "not-an-id", "--author", "alice"}},
			{name: "ticket delete invalid children mode", args: []string{"ticket", "delete", "APP-aaaaaa", "--children", "bogus", "--author", "alice"}},
			{name: "state close-completed explicit empty reason", args: []string{"state", "close-completed", "--reason", "", "--author", "alice"}},
			{name: "state close-completed whitespace-only reason", args: []string{"state", "close-completed", "--reason", "   \t", "--author", "alice"}},
			{name: "state close-completed invalid on-claimed", args: []string{"state", "close-completed", "--reason", "done", "--on-claimed", "bogus", "--author", "alice"}},
			{name: "state close-completed empty workspace", args: []string{"state", "close-completed", "--reason", "done", "--author", "alice", "--workspace", ""}},
			{name: "state close-completed invalid prefix", args: []string{"state", "close-completed", "--reason", "done", "--author", "alice", "--prefix", "123"}},
			{name: "state close-completed missing author", args: []string{"state", "close-completed", "--reason", "done"}},
			{name: "state close-completed invalid label", args: []string{"state", "close-completed", "--reason", "done", "--label", "bad", "--author", "alice"}},
			{name: "state close-completed invalid parent", args: []string{"state", "close-completed", "--parent", "not-an-id", "--author", "alice"}},
			{name: "state close-completed empty parent", args: []string{"state", "close-completed", "--parent", "", "--author", "alice"}},
			{name: "state close-completed invalid ancestors", args: []string{"state", "close-completed", "--ancestors", "bogus", "--author", "alice"}},
			{name: "state close-completed parent with ancestors=none", args: []string{"state", "close-completed", "--parent", "APP-aaaaaa", "--ancestors", "none", "--author", "alice"}},
			{name: "state close-completed invalid priority", args: []string{"state", "close-completed", "--priority", "P9", "--author", "alice"}},
			{name: "state close-completed empty created-by", args: []string{"state", "close-completed", "--created-by", "", "--author", "alice"}},
			{name: "claim break invalid ticket id", args: []string{"claim", "break", "bad"}},
			{name: "claim break empty workspace", args: []string{"claim", "break", "APP-aaaaaa", "--workspace", ""}},
			{name: "workspace init missing prefix", args: []string{"workspace", "init"}},
			{name: "workspace init invalid prefix", args: []string{"workspace", "init", "lowercase"}},
			{name: "workspace reset empty workspace", args: []string{"workspace", "reset", "--workspace", ""}},
			{name: "workspace fix search_index missing author", args: []string{"workspace", "fix", "search_index"}},
			{name: "bundle restore negative tolerance", args: []string{"bundle", "restore", "in.npb", "--tolerance-seconds", "-1"}},
			{name: "bundle merge negative tolerance", args: []string{"bundle", "merge", "in.npb", "--tolerance-seconds", "-1"}},
		}

		for _, tc := range invalid {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				// Given
				stub := &stubService{}
				openerCalled := false
				opener := func() (io.Reader, io.Writer, func() error, error) {
					openerCalled = true
					return nil, nil, nil, errors.New("must not prompt")
				}

				// When
				code, out, errOut := runNPWithOpener(t, stub, nil, opener, tc.args...)

				// Then
				if openerCalled || stub.calledMethod != "" || code != 2 || out != "" || errOut == "" {
					t.Fatalf("expected exit 2 before prompting for %v, got opened=%v called=%q code=%d out=%q err=%q",
						tc.args, openerCalled, stub.calledMethod, code, out, errOut)
				}
			})
		}
	})

	t.Run("state close-completed omitted reason prompts and forwards unset reason", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubService{}
		tty := &autoConfirmTTY{}

		// When
		code, _, errOut := runNPWithOpener(t, stub, nil, tty.opener(), "state", "close-completed", "--author", "alice")

		// Then
		if !tty.opened || code != 0 || errOut != "" || stub.calledMethod != "StateCloseCompleted" {
			t.Fatalf("opened=%v code=%d err=%q called=%q", tty.opened, code, errOut, stub.calledMethod)
		}
		if stub.stateCloseCompletedReq.ClosingReason != "" || stub.stateCloseCompletedReq.ClosingReasonSet {
			t.Fatalf("expected omitted reason, got ClosingReason=%q ClosingReasonSet=%v",
				stub.stateCloseCompletedReq.ClosingReason, stub.stateCloseCompletedReq.ClosingReasonSet)
		}
	})

	t.Run("state close-completed empty --on-claimed defaults to fail and prompts", func(t *testing.T) {
		t.Parallel()

		// Given
		stub := &stubService{}
		tty := &autoConfirmTTY{}

		// When
		code, _, errOut := runNPWithOpener(t, stub, nil, tty.opener(), "state", "close-completed", "--reason", "done", "--on-claimed", "", "--author", "alice")

		// Then
		if !tty.opened || code != 0 || errOut != "" || stub.calledMethod != "StateCloseCompleted" || stub.stateCloseCompletedReq.OnClaimed != core.OnClaimedFail {
			t.Fatalf("opened=%v code=%d err=%q called=%q onClaimed=%q",
				tty.opened, code, errOut, stub.calledMethod, stub.stateCloseCompletedReq.OnClaimed)
		}
	})

	t.Run("bundle restore and merge escape control characters in prompt path", func(t *testing.T) {
		t.Parallel()

		for _, cmdArgs := range [][]string{
			{"bundle", "restore", "evil\r\n\x1b[31m.npb"},
			{"bundle", "merge", "evil\r\n\x1b[31m.npb"},
		} {
			// Given
			stub := &stubService{}
			tty := &autoConfirmTTY{}

			// When
			code, _, errOut := runNPWithOpener(t, stub, nil, tty.opener(), cmdArgs...)

			// Then
			if !tty.opened || code != 0 || errOut != "" {
				t.Fatalf("%v: opened=%v code=%d err=%q", cmdArgs, tty.opened, code, errOut)
			}
			prompt := tty.promptBuf.String()
			if strings.Contains(prompt, "\x1b") || strings.Contains(prompt, "\r") || strings.Contains(prompt, "evil\n") {
				t.Fatalf("%v: expected control characters in path to be escaped in prompt, got %q", cmdArgs, prompt)
			}
		}
	})
}
