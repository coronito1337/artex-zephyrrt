package db

import (
	"fmt"
	"unicode/utf8"
)

const (
	// Project scope is not capped by rule count; request body size remains the
	// backstop. Raw and normalized textual payloads are bounded by rune count.
	MaxProjectScopeRawRunes   = 1024
	MaxProjectScopeValueRunes = 1024
)

// ProjectScopeValidationError identifies a client-correctable scope error.
type ProjectScopeValidationError struct{ Message string }

func (e *ProjectScopeValidationError) Error() string { return e.Message }

// ValidateProjectScopeInputBounds applies request-wide limits before parsing.
func ValidateProjectScopeInputBounds(inputs []ScopeInput) error {
	for i, input := range inputs {
		if utf8.RuneCountInString(input.Value) > MaxProjectScopeRawRunes {
			return &ProjectScopeValidationError{Message: fmt.Sprintf(
				"project scope rule #%d raw value is too long: at most %d characters", i+1, MaxProjectScopeRawRunes,
			)}
		}
	}
	return nil
}

func validateParsedScopeBounds(rules []ParsedScope) error {
	for i, rule := range rules {
		if utf8.RuneCountInString(rule.Raw) > MaxProjectScopeRawRunes {
			return &ProjectScopeValidationError{Message: fmt.Sprintf(
				"project scope rule #%d raw value is too long: at most %d characters", i+1, MaxProjectScopeRawRunes,
			)}
		}
		if utf8.RuneCountInString(rule.Value) > MaxProjectScopeValueRunes {
			return &ProjectScopeValidationError{Message: fmt.Sprintf(
				"project scope rule #%d normalized value is too long: at most %d characters", i+1, MaxProjectScopeValueRunes,
			)}
		}
	}
	return nil
}

func parseScopeInputs(inputs []ScopeInput) (rules []ParsedScope, invalid int, validationErrors []string) {
	rules = make([]ParsedScope, 0, len(inputs))
	for _, input := range inputs {
		rule, err := ParseScopeInput(input)
		if err != nil {
			invalid++
			validationErrors = append(validationErrors, fmt.Sprintf("%s: %v", input.Value, err))
			continue
		}
		rules = append(rules, rule)
	}
	return rules, invalid, validationErrors
}
