package nit

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io"
	"unicode/utf8"

	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
	"github.com/pinkhop/nitpicking/internal/driving/shared"
)

func readStdinJSONBytes(streams shared.IOStreams, hint string) ([]byte, error) {
	if streams.StdinIsTTY {
		err := core.NewError(core.CategoryValidationError, "stdin_required", "JSON input required on stdin",
			"stdin is connected to a terminal; supply a single JSON object on stdin")
		err.Hint = hint
		return nil, err
	}
	raw, err := io.ReadAll(streams.Stdin)
	if err != nil {
		return nil, core.TranslateStorageError(&core.StorageError{Kind: core.StorageIOError, Message: "read stdin", Cause: err})
	}
	if !utf8.Valid(raw) {
		return nil, core.NewError(core.CategoryValidationError, "invalid_stdin_json", "Invalid UTF-8 on stdin",
			"stdin input must be valid UTF-8")
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		err := core.NewError(core.CategoryValidationError, "stdin_required", "Empty stdin",
			"stdin is empty; supply a single JSON object on stdin")
		err.Hint = hint
		return nil, err
	}
	return raw, nil
}

func decodeStrictObject(raw []byte) (map[string]jsontext.Value, error) {
	dec := jsontext.NewDecoder(bytes.NewReader(raw))
	tok, err := dec.ReadToken()
	if err != nil {
		return nil, core.NewError(core.CategoryValidationError, "invalid_stdin_json", "Invalid JSON on stdin", err.Error())
	}
	if tok.Kind() != '{' {
		return nil, core.NewError(core.CategoryValidationError, "invalid_stdin_json", "Expected JSON object",
			fmt.Sprintf("stdin must be a single JSON object, got %s", tok.Kind()))
	}

	fields := make(map[string]jsontext.Value)
	for dec.PeekKind() != '}' {
		kTok, err := dec.ReadToken()
		if err != nil {
			return nil, core.NewError(core.CategoryValidationError, "invalid_stdin_json", "Invalid JSON on stdin", err.Error())
		}
		if kTok.Kind() != '"' {
			return nil, core.NewError(core.CategoryValidationError, "invalid_stdin_json", "Invalid JSON key", "expected string key")
		}
		key := kTok.String()
		if _, dup := fields[key]; dup {
			return nil, core.NewError(core.CategoryValidationError, "invalid_stdin_json", "Duplicate JSON key",
				fmt.Sprintf("duplicate key %q in stdin JSON", key))
		}
		val, err := dec.ReadValue()
		if err != nil {
			return nil, core.NewError(core.CategoryValidationError, "invalid_stdin_json", "Invalid JSON value", err.Error())
		}
		fields[key] = bytes.Clone(val)
	}
	// Consume '}'
	if _, err := dec.ReadToken(); err != nil {
		return nil, core.NewError(core.CategoryValidationError, "invalid_stdin_json", "Invalid JSON on stdin", err.Error())
	}
	// Reject trailing tokens.
	if _, err := dec.ReadToken(); err != io.EOF {
		return nil, core.NewError(core.CategoryValidationError, "invalid_stdin_json", "Trailing data on stdin",
			"stdin must contain exactly one JSON object")
	}
	return fields, nil
}

func unmarshalStrictString(val jsontext.Value, field string) (string, error) {
	if bytes.Equal(bytes.TrimSpace(val), []byte("null")) {
		return "", core.NewError(core.CategoryValidationError, "invalid_stdin_json", "Null not allowed",
			fmt.Sprintf("field %q must not be null", field))
	}
	var s string
	if err := json.Unmarshal(val, &s); err != nil {
		return "", core.NewError(core.CategoryValidationError, "invalid_stdin_json", "Invalid field type",
			fmt.Sprintf("field %q must be a string", field))
	}
	return s, nil
}

func unmarshalNullableString(val jsontext.Value, field string) (*string, error) {
	if bytes.Equal(bytes.TrimSpace(val), []byte("null")) {
		return nil, nil
	}
	var s string
	if err := json.Unmarshal(val, &s); err != nil {
		return nil, core.NewError(core.CategoryValidationError, "invalid_stdin_json", "Invalid field type",
			fmt.Sprintf("field %q must be a string or null", field))
	}
	return &s, nil
}

func parseTicketCreateStdin(streams shared.IOStreams) (core.TicketCreateRequest, error) {
	raw, err := readStdinJSONBytes(streams, `Pipe a JSON object to stdin, e.g. echo '{"title":"Fix bug"}' | nit ticket create --author agent-1`)
	if err != nil {
		return core.TicketCreateRequest{}, err
	}
	fields, err := decodeStrictObject(raw)
	if err != nil {
		return core.TicketCreateRequest{}, err
	}

	var req core.TicketCreateRequest
	hasTitle := false
	for k, v := range fields {
		switch k {
		case "title":
			s, err := unmarshalStrictString(v, "title")
			if err != nil {
				return core.TicketCreateRequest{}, err
			}
			req.Title = s
			hasTitle = true
		case "description":
			sp, err := unmarshalNullableString(v, "description")
			if err != nil {
				return core.TicketCreateRequest{}, err
			}
			if sp != nil {
				req.Description = *sp
			}
		case "acceptance_criteria":
			sp, err := unmarshalNullableString(v, "acceptance_criteria")
			if err != nil {
				return core.TicketCreateRequest{}, err
			}
			if sp != nil {
				req.AcceptanceCriteria = *sp
			}
		case "priority":
			s, err := unmarshalStrictString(v, "priority")
			if err != nil {
				return core.TicketCreateRequest{}, err
			}
			pri, err := core.ParsePriority(s)
			if err != nil {
				return core.TicketCreateRequest{}, err
			}
			req.Priority = pri
		case "state":
			s, err := unmarshalStrictString(v, "state")
			if err != nil {
				return core.TicketCreateRequest{}, err
			}
			req.State = crdt.State(s)
		case "parent":
			sp, err := unmarshalNullableString(v, "parent")
			if err != nil {
				return core.TicketCreateRequest{}, err
			}
			if sp != nil && *sp == "" {
				return core.TicketCreateRequest{}, core.NewError(core.CategoryValidationError, "invalid_value", "Invalid parent",
					"parent cannot be empty string; omit or pass null")
			}
			req.Parent = sp
		case "labels":
			lps, err := parseLabelsObjectJSON(v)
			if err != nil {
				return core.TicketCreateRequest{}, err
			}
			req.Labels = lps
		default:
			return core.TicketCreateRequest{}, core.NewError(core.CategoryValidationError, "invalid_stdin_json", "Unknown JSON field",
				fmt.Sprintf("unrecognized field %q in ticket create input", k))
		}
	}
	if !hasTitle {
		return core.TicketCreateRequest{}, core.NewError(core.CategoryValidationError, "invalid_stdin_json", "Missing title",
			`field "title" is required in ticket create input`)
	}
	return req, nil
}

func parseLabelsObjectJSON(val jsontext.Value) ([]core.LabelPair, error) {
	if bytes.Equal(bytes.TrimSpace(val), []byte("null")) {
		return nil, core.NewError(core.CategoryValidationError, "invalid_stdin_json", "Null not allowed",
			`field "labels" must be a JSON object, not null`)
	}
	labelFields, err := decodeStrictObject(val)
	if err != nil {
		return nil, core.NewError(core.CategoryValidationError, "invalid_stdin_json", "Invalid labels object",
			`field "labels" must be a JSON object mapping string keys to string values`)
	}
	out := make([]core.LabelPair, 0, len(labelFields))
	seenLower := make(map[string]bool, len(labelFields))
	for lk, lv := range labelFields {
		lower := crdt.ASCIILower(lk)
		if seenLower[lower] {
			return nil, core.NewError(core.CategoryValidationError, "invalid_stdin_json", "Duplicate label key",
				fmt.Sprintf("duplicate label key %q (case-insensitive)", lk))
		}
		seenLower[lower] = true
		valStr, err := unmarshalStrictString(lv, "labels."+lk)
		if err != nil {
			return nil, err
		}
		out = append(out, core.LabelPair{Key: lk, Value: valStr})
	}
	return out, nil
}

func parseTicketUpdateStdin(streams shared.IOStreams) (core.TicketUpdateRequest, error) {
	raw, err := readStdinJSONBytes(streams, `Pipe a JSON patch object to stdin, e.g. echo '{"title":"New title"}' | nit ticket update PRJ-aaaaaa --author agent-1`)
	if err != nil {
		return core.TicketUpdateRequest{}, err
	}
	fields, err := decodeStrictObject(raw)
	if err != nil {
		return core.TicketUpdateRequest{}, err
	}
	if len(fields) == 0 {
		return core.TicketUpdateRequest{}, core.NewError(core.CategoryValidationError, "empty_patch", "Empty patch",
			"ticket update stdin JSON must specify at least one field")
	}

	var req core.TicketUpdateRequest
	for k, v := range fields {
		switch k {
		case "title":
			s, err := unmarshalStrictString(v, "title")
			if err != nil {
				return core.TicketUpdateRequest{}, err
			}
			req.Title = &s
		case "description":
			sp, err := unmarshalNullableString(v, "description")
			if err != nil {
				return core.TicketUpdateRequest{}, err
			}
			empty := ""
			if sp == nil {
				req.Description = &empty
			} else {
				req.Description = sp
			}
		case "acceptance_criteria":
			sp, err := unmarshalNullableString(v, "acceptance_criteria")
			if err != nil {
				return core.TicketUpdateRequest{}, err
			}
			empty := ""
			if sp == nil {
				req.AcceptanceCriteria = &empty
			} else {
				req.AcceptanceCriteria = sp
			}
		case "priority":
			s, err := unmarshalStrictString(v, "priority")
			if err != nil {
				return core.TicketUpdateRequest{}, err
			}
			pri, err := core.ParsePriority(s)
			if err != nil {
				return core.TicketUpdateRequest{}, err
			}
			req.Priority = &pri
		case "parent":
			sp, err := unmarshalNullableString(v, "parent")
			if err != nil {
				return core.TicketUpdateRequest{}, err
			}
			req.ParentSet = true
			req.Parent = sp
		default:
			return core.TicketUpdateRequest{}, core.NewError(core.CategoryValidationError, "invalid_stdin_json", "Unknown JSON field",
				fmt.Sprintf("unrecognized field %q in ticket update input", k))
		}
	}
	return req, nil
}

func parseCommentAddStdin(streams shared.IOStreams) (string, error) {
	raw, err := readStdinJSONBytes(streams, `Pipe a JSON object to stdin, e.g. echo '{"body":"Progress note"}' | nit comment add --ticket PRJ-aaaaaa --author agent-1`)
	if err != nil {
		return "", err
	}
	fields, err := decodeStrictObject(raw)
	if err != nil {
		return "", err
	}
	var body string
	hasBody := false
	for k, v := range fields {
		switch k {
		case "body":
			s, err := unmarshalStrictString(v, "body")
			if err != nil {
				return "", err
			}
			body = s
			hasBody = true
		default:
			return "", core.NewError(core.CategoryValidationError, "invalid_stdin_json", "Unknown JSON field",
				fmt.Sprintf("unrecognized field %q in comment add input", k))
		}
	}
	if !hasBody {
		return "", core.NewError(core.CategoryValidationError, "invalid_stdin_json", "Missing body",
			`field "body" is required in comment add input`)
	}
	return body, nil
}

func parseStateCloseStdin(streams shared.IOStreams) (string, error) {
	raw, err := readStdinJSONBytes(streams, `Pipe a JSON object to stdin, e.g. echo '{"closing_reason":"Completed and tested."}' | nit state close PRJ-aaaaaa --author agent-1`)
	if err != nil {
		return "", err
	}
	fields, err := decodeStrictObject(raw)
	if err != nil {
		return "", err
	}
	var reason string
	hasReason := false
	for k, v := range fields {
		switch k {
		case "closing_reason":
			s, err := unmarshalStrictString(v, "closing_reason")
			if err != nil {
				return "", err
			}
			reason = s
			hasReason = true
		default:
			return "", core.NewError(core.CategoryValidationError, "invalid_stdin_json", "Unknown JSON field",
				fmt.Sprintf("unrecognized field %q in state close input", k))
		}
	}
	if !hasReason {
		return "", core.NewError(core.CategoryValidationError, "invalid_stdin_json", "Missing closing_reason",
			`field "closing_reason" is required in state close input`)
	}
	return reason, nil
}
