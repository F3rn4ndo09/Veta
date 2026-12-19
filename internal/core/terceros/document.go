// Package terceros is the single master of third parties (customers,
// suppliers and employees), with DIAN document normalization and check digit.
package terceros

import (
	"errors"
	"regexp"
	"strings"
	"unicode"
)

// DocType is the DIAN document type code.
type DocType string

// Document type codes.
//
// UNVERIFIED: this list comes from the Task 9 brief and could not be checked
// against the DIAN site from the build environment. It must be verified
// against the current DIAN technical annex for electronic invoicing before
// Phase 2 (DIAN documents) relies on it. The list is duplicated in the
// terceros_doc_type_valid CHECK of migration 00008, so a correction needs a
// code change plus a new migration.
const (
	DocRegistroCivil         DocType = "11"
	DocTarjetaIdentidad      DocType = "12"
	DocCedulaCiudadania      DocType = "13"
	DocTarjetaExtranjeria    DocType = "21"
	DocCedulaExtranjeria     DocType = "22"
	DocNIT                   DocType = "31"
	DocPasaporte             DocType = "41"
	DocIdentificacionExtranj DocType = "42"
	DocPEP                   DocType = "47"
	DocPPT                   DocType = "48"
	DocNITOtroPais           DocType = "50"
)

// docTypes lists the accepted types.
var docTypes = map[DocType]bool{
	DocRegistroCivil: true, DocTarjetaIdentidad: true, DocCedulaCiudadania: true,
	DocTarjetaExtranjeria: true, DocCedulaExtranjeria: true, DocNIT: true,
	DocPasaporte: true, DocIdentificacionExtranj: true, DocPEP: true, DocPPT: true,
	DocNITOtroPais: true,
}

// Valid reports whether t is an accepted document type.
func (t DocType) Valid() bool { return docTypes[t] }

// Alphanumeric reports whether numbers of this type may contain letters.
func (t DocType) Alphanumeric() bool {
	return t == DocPasaporte || t == DocIdentificacionExtranj || t == DocNITOtroPais
}

// HasDV reports whether the type carries a check digit (only the NIT).
func (t DocType) HasDV() bool { return t == DocNIT }

// dvWeights are the DIAN weights, applied from the rightmost digit.
var dvWeights = [...]int{3, 7, 13, 17, 19, 23, 29, 37, 41, 43, 47, 53, 59, 67, 71}

// maxDigits is the longest number the DV algorithm supports.
const maxDigits = len(dvWeights)

// ErrBadDVInput is returned by ComputeDV for input that is not 1 to 15 digits.
var ErrBadDVInput = errors.New("terceros: check digit input must be 1 to 15 digits")

// ComputeDV returns the DIAN modulo-11 check digit of a numeric NIT, which
// must hold only digits (1 to 15 of them).
func ComputeDV(number string) (int, error) {
	if number == "" || len(number) > len(dvWeights) {
		return 0, ErrBadDVInput
	}
	sum := 0
	for i := len(number) - 1; i >= 0; i-- {
		c := number[i]
		if c < '0' || c > '9' {
			return 0, ErrBadDVInput
		}
		sum += int(c-'0') * dvWeights[len(number)-1-i]
	}
	r := sum % 11
	if r < 2 {
		return r, nil
	}
	return 11 - r, nil
}

// NormalizeNumber keeps only the digits of s ("NIT 800.197.268" → "800197268").
// A check digit written after a hyphen is kept in the digits; use SplitDV
// first to separate it.
func NormalizeNumber(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// NormalizeAlphanumeric uppercases s and removes spaces, dots and hyphens, for
// the alphanumeric types (41, 42, 50).
func NormalizeAlphanumeric(s string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(s) {
		if unicode.IsSpace(r) || r == '.' || r == '-' {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// SplitDV separates a check digit written after the last hyphen
// ("800.197.268-4" → "800197268", 4). The number is normalized to digits. dv is
// nil when no single digit follows a hyphen.
func SplitDV(s string) (number string, dv *int) {
	s = strings.TrimSpace(s)
	if i := strings.LastIndex(s, "-"); i >= 0 {
		tail := strings.TrimSpace(s[i+1:])
		head := NormalizeNumber(s[:i])
		if len(tail) == 1 && tail[0] >= '0' && tail[0] <= '9' && head != "" {
			d := int(tail[0] - '0')
			return head, &d
		}
	}
	return NormalizeNumber(s), nil
}

// typeLabels are the optional prefixes ("NIT 800197268") accepted for each
// numeric type, written without dots.
var typeLabels = map[DocType]string{
	DocNIT: "NIT", DocCedulaCiudadania: "CC", DocCedulaExtranjeria: "CE",
	DocTarjetaIdentidad: "TI", DocRegistroCivil: "RC", DocPEP: "PEP", DocPPT: "PPT",
}

var (
	labelRe   = regexp.MustCompile(`^([A-Z][A-Z.]*)[\s.:#-]*`)
	numericRe = regexp.MustCompile(`^[0-9][0-9.,\s-]*$`)
	alnumRe   = regexp.MustCompile(`^[A-Z0-9]{1,20}$`)
)

// Errors of ParseNumber; the service reports both on the doc_number field.
var (
	ErrNumberChars = errors.New("terceros: document number has invalid characters")
	ErrNumberEmpty = errors.New("terceros: document number is empty or zero")
)

// ParseNumber normalizes a document number for type t.
//
// Numeric types: trim, uppercase, strip one optional label that matches the
// type ("NIT", "N.I.T.", "CC"…), require digits with . , space - separators,
// split a check digit written after the last hyphen, drop separators and
// leading zeros (empty or all-zero is rejected). Alphanumeric types
// (41, 42, 50): uppercase, drop spaces, dots and hyphens, require 1 to 20
// letters or digits. dv is the check digit found in the text, if any.
func ParseNumber(t DocType, raw string) (number string, dv *int, err error) {
	s := strings.ToUpper(strings.TrimSpace(raw))
	if t.Alphanumeric() {
		n := NormalizeAlphanumeric(s)
		if !alnumRe.MatchString(n) {
			return "", nil, ErrNumberChars
		}
		return n, nil, nil
	}
	if m := labelRe.FindStringSubmatch(s); m != nil {
		if strings.ReplaceAll(m[1], ".", "") != typeLabels[t] {
			return "", nil, ErrNumberChars
		}
		s = s[len(m[0]):]
	}
	if !numericRe.MatchString(s) {
		return "", nil, ErrNumberChars
	}
	number, dv = SplitDV(s)
	number = strings.TrimLeft(number, "0")
	if number == "" {
		return "", nil, ErrNumberEmpty
	}
	return number, dv, nil
}
