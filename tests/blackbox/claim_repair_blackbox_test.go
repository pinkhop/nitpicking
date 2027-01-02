//go:build blackbox && !windows

package blackbox_test

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"zombiezen.com/go/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"
)

// editDatabase runs query on the workspace database directly, as an edit made outside the program.
func editDatabase(t *testing.T, dbPath, query string) {
	t.Helper()
	conn, err := sqlite.OpenConn(dbPath, sqlite.OpenReadWrite)
	if err != nil {
		t.Fatalf("precondition failed: open database: %v", err)
	}
	execErr := sqlitex.ExecuteTransient(conn, query, nil)
	if closeErr := conn.Close(); execErr != nil || closeErr != nil {
		t.Fatalf("precondition failed: edit database: exec=%v close=%v", execErr, closeErr)
	}
}

// printedClaimFix matches the command that doctor prints for damaged claims.
var printedClaimFix = regexp.MustCompile(`nitpicking (workspace fix local_claims --author <name> --workspace \S+) to remove`)

// TestBlackbox_DamagedClaim_FollowingDoctorRemovesOnlyThatClaim edits one of three claims in the
// database, and then does what doctor prints.
func TestBlackbox_DamagedClaim_FollowingDoctorRemovesOnlyThatClaim(t *testing.T) {
	nitpickingBin := binPath(t, "nitpicking")
	nitBin := binPath(t, "nit")

	// Given: three tickets, each claimed by an agent that keeps its token
	dir := t.TempDir()
	if code, _, errOut := runCLIConfirmed(t, nitpickingBin, dir, "", "workspace", "init", "APP"); code != 0 {
		t.Fatalf("precondition failed: workspace init: code=%d err=%q", code, errOut)
	}
	var ticketIDs, tokens []string
	for _, title := range []string{"Damaged", "Second", "Third"} {
		_, created, _ := runCLI(t, nitBin, dir, `{"title":"`+title+`"}`, "ticket", "create", "--author", "alice")
		var ticket struct {
			TicketID string `json:"ticket_id"`
		}
		if err := json.Unmarshal([]byte(created), &ticket); err != nil {
			t.Fatalf("precondition failed: ticket create: %v: %s", err, created)
		}
		_, acquired, _ := runCLI(t, nitBin, dir, "", "claim", "acquire", ticket.TicketID, "--author", "agent-of-"+strings.ToLower(title))
		var claim struct {
			ClaimToken string `json:"claim_token"`
		}
		if err := json.Unmarshal([]byte(acquired), &claim); err != nil || claim.ClaimToken == "" {
			t.Fatalf("precondition failed: claim acquire: %v: %s", err, acquired)
		}
		ticketIDs = append(ticketIDs, ticket.TicketID)
		tokens = append(tokens, claim.ClaimToken)
	}
	damagedID := ticketIDs[0]
	dbPath := filepath.Join(dir, ".np", "replica.npdb")
	editDatabase(t, dbPath, `UPDATE local_claims SET claim_author = 'untrusted-text' WHERE ticket_id = '`+damagedID+`';`)
	readDatabase := func() []byte {
		return append(readOptionalFile(t, dbPath), readOptionalFile(t, dbPath+"-wal")...)
	}
	before := readDatabase()

	type outcome struct {
		code int
		out  string // stdout, and then stderr
	}
	runNit := func(args ...string) outcome {
		code, out, errOut := runCLI(t, nitBin, dir, "", args...)
		return outcome{code, out + errOut}
	}
	elsewhere := t.TempDir()

	// When: an agent runs into the damage, and an operator follows doctor from another directory
	failedList := runNit("query", "list")
	nitReport := runNit("workspace", "doctor")
	nitFix := runNit("workspace", "fix", "local_claims", "--author", "alice")
	nitPreview := runNit("workspace", "fix", "local_claims", "--dry-run", "--author", "alice")

	_, operatorReport, _ := runCLI(t, nitpickingBin, elsewhere, "", "workspace", "doctor", "--workspace", dir)
	printed := printedClaimFix.FindStringSubmatch(operatorReport)
	if printed == nil {
		t.Fatalf("doctor does not print the command for the fix: %s", operatorReport)
	}
	fixArgs := strings.Fields(strings.ReplaceAll(printed[1], "<name>", "alice"))
	previewCode, preview, previewErr := runCLIWithoutTTY(t, nitpickingBin, elsewhere, "", append(fixArgs, "--dry-run")...)
	noTerminalCode, _, noTerminalErr := runCLIWithoutTTY(t, nitpickingBin, elsewhere, "", fixArgs...)
	mismatch := runCLIWithPTYMode(t, nitpickingBin, elsewhere, "", "mismatch", fixArgs...)
	afterRefusals := readDatabase()

	confirmed := runCLIWithPTYMode(t, nitpickingBin, elsewhere, "", "exact", fixArgs...)
	repairedReport := runNit("workspace", "doctor")
	list := runNit("query", "list")
	claims := runNit("claim", "list")
	releases := []outcome{
		runNit("claim", "release", ticketIDs[1], "--claim-token", tokens[1]),
		runNit("claim", "release", ticketIDs[2], "--claim-token", tokens[2]),
	}
	againCode, again, againErr := runCLIWithoutTTY(t, nitpickingBin, elsewhere, "", fixArgs...)
	reacquired := runNit("claim", "acquire", damagedID, "--author", "bob")

	// Then: before the repair, nit reports the damage but cannot repair it
	if failedList.code != 1 || !strings.Contains(failedList.out, `"storage_error"`) {
		t.Errorf("nit query list on damaged claims: %+v", failedList)
	}
	for _, want := range []string{`"healthy":false`, `"check_id":"local_claims"`, `"ticket_ids":["` + damagedID + `"]`, `"fixable":false`} {
		if !strings.Contains(nitReport.out, want) {
			t.Errorf("nit doctor does not contain %s: %s", want, nitReport.out)
		}
	}
	for _, refused := range []outcome{nitFix, nitPreview} {
		if refused.code != 2 || !strings.Contains(refused.out, `"validation_error"`) {
			t.Errorf("nit workspace fix local_claims: %+v", refused)
		}
	}
	for _, nitOutput := range []outcome{failedList, nitReport, nitFix, nitPreview} {
		if strings.Contains(strings.ToLower(strings.ReplaceAll(nitOutput.out, dir, "")), "nitpicking") {
			t.Errorf("nit output names nitpicking: %s", nitOutput.out)
		}
	}

	// Then: nothing changes until the operator confirms
	if previewCode != 0 || preview != damagedID+"\twould_remove_claim\n" {
		t.Errorf("preview: code=%d out=%q err=%q", previewCode, preview, previewErr)
	}
	if noTerminalCode != 2 || !strings.Contains(noTerminalErr, "controlling terminal") {
		t.Errorf("without a terminal: code=%d err=%q", noTerminalCode, noTerminalErr)
	}
	if mismatch.Code != 2 || !strings.Contains(mismatch.TTY, "workspace fix local_claims (removes 1 claim(s): "+damagedID+")") {
		t.Errorf("mismatch: %+v", mismatch)
	}
	if !bytes.Equal(before, afterRefusals) {
		t.Error("the database changed before the repair was confirmed")
	}

	// Then: the repair removes only the damaged claim
	if confirmed.Code != 0 || !confirmed.Prompted || confirmed.Stdout != damagedID+"\tremoved_claim\n" {
		t.Fatalf("confirmed: %+v", confirmed)
	}
	if !strings.Contains(repairedReport.out, `"healthy":true`) || list.code != 0 {
		t.Errorf("after the repair: doctor %+v, query list %+v", repairedReport, list)
	}
	if strings.Contains(claims.out, damagedID) || !strings.Contains(claims.out, "agent-of-second") || !strings.Contains(claims.out, "agent-of-third") {
		t.Errorf("claims after the repair: %s", claims.out)
	}
	for _, release := range releases {
		if release.code != 0 {
			t.Errorf("a surviving claim cannot be released with its token: %+v", release)
		}
	}
	if againCode != 0 || again != "" || againErr != "" {
		t.Errorf("a second repair: code=%d out=%q err=%q", againCode, again, againErr)
	}
	if reacquired.code != 0 {
		t.Errorf("claim acquire after the repair: %+v", reacquired)
	}

	// Then: no output shows a token or the text of the untrusted claim
	everyOutput := strings.Join([]string{
		failedList.out, nitReport.out, nitFix.out, nitPreview.out, operatorReport, preview, previewErr, noTerminalErr,
		mismatch.Stdout, mismatch.Stderr, mismatch.TTY, confirmed.Stdout, confirmed.Stderr, confirmed.TTY, repairedReport.out, claims.out,
	}, "\n")
	for _, secret := range append([]string{"untrusted-text"}, tokens...) {
		if strings.Contains(everyOutput, secret) {
			t.Errorf("an output contains %q", secret)
		}
	}
}
