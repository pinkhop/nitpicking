package core

import "fmt"

// The rules in this file decide which workspace a command may use. They live here, and not in
// the storage adapters, so that every adapter applies them alike and reports the same errors.

// InferPrefixFromIDs returns the prefix that the supplied ticket and comment IDs share, or ""
// if there are none. It fails if an ID disagrees with explicitPrefix or with another ID. An
// empty explicitPrefix, or an empty element of idPrefixes, imposes nothing.
func InferPrefixFromIDs(explicitPrefix string, idPrefixes []string) (string, error) {
	var inferred string
	for _, idPrefix := range idPrefixes {
		if idPrefix == "" {
			continue
		}
		if explicitPrefix != "" && idPrefix != explicitPrefix {
			err := NewError(CategoryPrefixMismatch, "id_prefix_mismatch", "Prefix mismatch",
				fmt.Sprintf("ID prefix %q does not match expected prefix %q", idPrefix, explicitPrefix))
			err.Context = &ErrorContext{ExpectedPrefix: explicitPrefix, ActualPrefix: idPrefix}
			return "", err
		}
		if inferred == "" {
			inferred = idPrefix
		} else if idPrefix != inferred {
			err := NewError(CategoryPrefixMismatch, "mixed_id_prefixes", "Mixed ID prefixes",
				fmt.Sprintf("supplied IDs mix prefixes %q and %q", inferred, idPrefix))
			err.Context = &ErrorContext{ExpectedPrefix: inferred, ActualPrefix: idPrefix}
			return "", err
		}
	}
	return inferred, nil
}

// CheckWorkspacePrefix returns a workspace_prefix_mismatch error if a workspace named with
// --workspace has a prefix other than the ones that opts asks for, and nil otherwise. It
// compares the explicit prefix before the ID prefixes.
func CheckWorkspacePrefix(opts DiscoveryOptions, workspacePrefix string) error {
	if opts.ExplicitPrefix != "" && workspacePrefix != opts.ExplicitPrefix {
		return newWorkspacePrefixMismatchError(opts.ExplicitPrefix, workspacePrefix,
			fmt.Sprintf("workspace prefix %q does not match expected prefix %q", workspacePrefix, opts.ExplicitPrefix))
	}
	for _, idPrefix := range opts.IDPrefixes {
		if idPrefix != "" && idPrefix != workspacePrefix {
			return newWorkspacePrefixMismatchError(workspacePrefix, idPrefix,
				fmt.Sprintf("ID prefix %q does not match workspace prefix %q", idPrefix, workspacePrefix))
		}
	}
	return nil
}

func newWorkspacePrefixMismatchError(expected, actual, detail string) *Error {
	err := NewError(CategoryPrefixMismatch, "workspace_prefix_mismatch", "Prefix mismatch", detail)
	err.Context = &ErrorContext{ExpectedPrefix: expected, ActualPrefix: actual}
	return err
}
