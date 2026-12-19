#!/bin/sh
# Run `lake build` in formal/, format verified modules and #print axioms checks
# with human-readable descriptions, and enforce standard Lean 4 axioms only.
#
# Usage:
#   verify-formal.sh                            # build formal/ and audit output
#   verify-formal.sh --parse-log <path|->       # audit a captured lake log
#   verify-formal.sh --parse-log <path|-> --check-unused

set -eu

SCRIPT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
FORMAL_DIR=$(CDPATH= cd -- "$SCRIPT_DIR/.." && pwd)
DESC_FILE="$SCRIPT_DIR/theorem-descriptions.tsv"

parse_log=""
check_unused=""

while [ "$#" -gt 0 ]; do
  case "$1" in
    --parse-log)
      if [ "$#" -lt 2 ]; then
        printf 'error: --parse-log requires a file path (or - for stdin)\n' >&2
        exit 2
      fi
      parse_log="$2"
      shift 2
      ;;
    --check-unused)
      check_unused=1
      shift
      ;;
    -h|--help)
      printf 'Usage: %s [--parse-log <path|->] [--check-unused]\n' "$0"
      exit 0
      ;;
    *)
      printf 'error: unknown argument: %s\n' "$1" >&2
      exit 2
      ;;
  esac
done

if [ -z "$check_unused" ]; then
  if [ -n "$parse_log" ]; then
    check_unused=0
  else
    check_unused=1
  fi
fi

if [ ! -f "$DESC_FILE" ]; then
  printf 'error: missing theorem description table: %s\n' "$DESC_FILE" >&2
  exit 1
fi

run_audit() {
  log_input="$1"
  awk_prog='
    function trim(s) {
      sub(/^[ \t\r\n]+/, "", s)
      sub(/[ \t\r\n]+$/, "", s)
      return s
    }

    function normalize_name(raw,   clean) {
      clean = raw
      if (clean ~ /^_private\./) {
        sub(/^_private\..*\.0\./, "", clean)
      }
      return clean
    }

    function format_display_name(raw, clean,   disp) {
      disp = clean
      sub(/^Nitpicking\.BundleV1\./, "", disp)
      if (raw ~ /^_private\./) {
        disp = disp " (witness)"
      }
      return disp
    }

    function is_standard_axiom(ax) {
      return (ax == "propext" || ax == "Classical.choice" || ax == "Quot.sound")
    }

    function emit_module_header(action, mod,   desc) {
      total_modules++
      if (action == "Built") {
        built_modules++
      } else {
        replayed_modules++
      }
      if (printed_any_section) {
        printf "\n"
      }
      printed_any_section = 1
      desc = mod_desc[mod]
      if (desc != "") {
        printf "[%s] %s — %s\n", action, mod, desc
      } else {
        printf "[%s] %s\n", action, mod
      }
    }

    function process_axioms(file_loc, raw_name, raw_axioms,   clean, disp, phrase, s, n, i, ax, norm_list, bad_list, badge) {
      total_theorems++
      clean = normalize_name(raw_name)
      disp = format_display_name(raw_name, clean)
      seen_theorem[clean] = 1
      phrase = theorem_desc[clean]

      s = raw_axioms
      sub(/\].*$/, "", s)
      norm_list = ""
      bad_list = ""

      if (trim(s) != "") {
        n = split(s, parts, ",")
        for (i = 1; i <= n; i++) {
          ax = trim(parts[i])
          if (ax == "") {
            continue
          }
          if (norm_list == "") {
            norm_list = ax
          } else {
            norm_list = norm_list ", " ax
          }
          if (!is_standard_axiom(ax)) {
            if (bad_list == "") {
              bad_list = ax
            } else {
              bad_list = bad_list ", " ax
            }
          }
        }
      }

      if (norm_list == "") {
        badge = "no axioms"
      } else {
        badge = norm_list
      }

      if (bad_list != "") {
        fail_count++
        printf "  FAIL  %s — FORBIDDEN AXIOM(S): [%s] (declared: [%s]) at %s\n", disp, bad_list, badge, file_loc
      } else if (phrase == "") {
        fail_count++
        printf "  FAIL  %s — missing description in formal/scripts/theorem-descriptions.tsv [%s] at %s\n", disp, badge, file_loc
      } else {
        pass_count++
        printf "  PASS  %s — %s [%s]\n", disp, phrase, badge
      }
    }

    BEGIN {
      abort_code = 0
      in_axioms = 0
      total_modules = 0
      built_modules = 0
      replayed_modules = 0
      total_theorems = 0
      pass_count = 0
      fail_count = 0
      printed_any_section = 0

      while ((getline line < desc_file) > 0) {
        sub(/\r$/, "", line)
        if (line ~ /^[ \t]*#/ || line ~ /^[ \t]*$/) {
          continue
        }
        nf = split(line, cols, "\t")
        if (nf < 3) {
          printf "FAIL: malformed row in %s: %s\n", desc_file, line > "/dev/stderr"
          abort_code = 2
          exit 2
        }
        kind = cols[1]
        key = cols[2]
        val = cols[3]
        if (kind == "module") {
          mod_desc[key] = val
        } else if (kind == "theorem") {
          theorem_desc[key] = val
        } else {
          printf "FAIL: unknown entry kind %s in %s\n", kind, desc_file > "/dev/stderr"
          abort_code = 2
          exit 2
        }
      }
      close(desc_file)
    }

    {
      line = $0
      sub(/\r$/, "", line)
      if (index(line, "\r") > 0) {
        sub(/^.*\r/, "", line)
      }

      if (in_axioms) {
        axiom_buf = axiom_buf " " trim(line)
        if (index(axiom_buf, "]") > 0) {
          in_axioms = 0
          process_axioms(axiom_file, axiom_raw_name, axiom_buf)
        }
        next
      }

      if (line ~ /^[ \t]*(warning|error):/ || line ~ /^⚠/) {
        fail_count++
        printf "  FAIL  unexpected build diagnostic: %s\n", line
        next
      }

      if (line ~ /\[[0-9]+\/[0-9]+\] (Built|Replayed) /) {
        rest = line
        sub(/^.*\[[0-9]+\/[0-9]+\] /, "", rest)
        sp = index(rest, " ")
        action = substr(rest, 1, sp - 1)
        mod = trim(substr(rest, sp + 1))
        sub(/[ \t].*$/, "", mod)
        emit_module_header(action, mod)
        next
      }

      if (line ~ /^info: [^:]+:[0-9]+:[0-9]+: '\''.+'\'' (does not depend on any axioms|depends on axioms: \[)/) {
        rest = substr(line, 7)
        q1 = index(rest, ": '\''")
        file_loc = substr(rest, 1, q1 - 1)
        after_q1 = substr(rest, q1 + 3)

        q_no = index(after_q1, "'\'' does not depend on any axioms")
        q_dep = index(after_q1, "'\'' depends on axioms: [")
        if (q_no > 0) {
          raw_name = substr(after_q1, 1, q_no - 1)
          process_axioms(file_loc, raw_name, "")
        } else if (q_dep > 0) {
          raw_name = substr(after_q1, 1, q_dep - 1)
          buf = substr(after_q1, q_dep + 22)
          if (index(buf, "]") > 0) {
            process_axioms(file_loc, raw_name, buf)
          } else {
            in_axioms = 1
            axiom_file = file_loc
            axiom_raw_name = raw_name
            axiom_buf = buf
          }
        }
        next
      }

      if (line ~ /^info:/) {
        printf "  INFO  %s\n", line
        next
      }
    }

    END {
      if (abort_code != 0) {
        exit abort_code
      }

      if (in_axioms) {
        fail_count++
        printf "  FAIL  truncated #print axioms diagnostic for %s at %s\n", axiom_raw_name, axiom_file
      }

      if (total_theorems == 0) {
        fail_count++
        printf "  FAIL  no #print axioms diagnostics were observed in lake build output\n"
      }

      if (check_unused == 1) {
        for (k in theorem_desc) {
          if (!(k in seen_theorem)) {
            fail_count++
            printf "  FAIL  stale description in formal/scripts/theorem-descriptions.tsv (not emitted by lake build): %s\n", k
          }
        }
      }

      printf "\n"
      if (fail_count > 0) {
        printf "Summary: FAILED — %d check(s) failed (%d/%d audited theorems passed).\n", fail_count, pass_count, total_theorems
        exit 1
      }

      printf "Summary: %d proof modules verified (%d built, %d replayed); %d/%d audited theorems passed (standard Lean axioms only; 0 warnings, 0 sorry).\n", total_modules, built_modules, replayed_modules, pass_count, total_theorems
      printf "Guide:   formal/THEOREMS.md (run '\''make verify-formal-diff'\'' to cross-check Go crdt against crdt-oracle)\n"
    }
  '

  if [ "$log_input" = "-" ]; then
    awk -v desc_file="$DESC_FILE" -v check_unused="$check_unused" "$awk_prog"
  else
    awk -v desc_file="$DESC_FILE" -v check_unused="$check_unused" "$awk_prog" "$log_input"
  fi
}

if [ -n "$parse_log" ]; then
  if [ "$parse_log" != "-" ] && [ ! -r "$parse_log" ]; then
    printf 'error: cannot read log file: %s\n' "$parse_log" >&2
    exit 2
  fi
  run_audit "$parse_log"
  exit $?
fi

tmp_log=$(mktemp "${TMPDIR:-/tmp}/nitpicking-verify-formal.XXXXXX")
trap 'rm -f "$tmp_log"' EXIT INT TERM

printf 'Verifying Lean 4 formal proofs under formal/ (lake build)...\n\n'

lake_status=0
(cd "$FORMAL_DIR" && lake build) > "$tmp_log" 2>&1 || lake_status=$?

if [ "$lake_status" -ne 0 ]; then
  printf 'FAIL: lake build exited with code %d.\n\n' "$lake_status" >&2
  cat "$tmp_log" >&2
  exit "$lake_status"
fi

run_audit "$tmp_log"
