package cleaner

// Validator checks one property of the LLM output.
// Returns &validationError{Reason: ...} on failure, nil on success.
type Validator interface {
	Validate(input, output string) error
}
