// Package onboarding contains pure evidence rules. No handlers or database writes
// are registered by this package.
package onboarding

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

const NormalizationVersion = "1.0.1"

var identityFields = []string{"brand", "model", "color", "size", "pack", "gtin"}
var defaultRequiredFields = []string{"color", "size", "pack"}
var sourceRank = map[string]int{"manual": 4, "option": 3, "catalog": 2, "title": 1, "description": 0}

type Attribute struct {
	Name      string `json:"name"`
	Raw       string `json:"raw"`
	Source    string `json:"source"`
	Verified  bool   `json:"verified"`
	System    string `json:"system,omitempty"`
	SizeState string `json:"size_state,omitempty"`
}

type Snapshot struct {
	ConnectionID      string      `json:"connection_id,omitempty"`
	ListingID         string      `json:"listing_id"`
	Channel           string      `json:"channel"`
	ListingKind       string      `json:"listing_kind"`
	ExternalSKU       string      `json:"external_sku"`
	ExternalProductID string      `json:"external_product_id,omitempty"`
	ExternalVariantID string      `json:"external_variant_id,omitempty"`
	Title             string      `json:"title"`
	Attributes        []Attribute `json:"attributes"`
	Images            []string    `json:"images,omitempty"`
	Price             any         `json:"price,omitempty"`
	Quantity          any         `json:"quantity,omitempty"`
}

type Evidence struct {
	Name      string `json:"name"`
	Raw       string `json:"raw"`
	Source    string `json:"source"`
	Verified  bool   `json:"verified"`
	System    string `json:"system"`
	SizeState string `json:"size_state"`
	Value     string `json:"value"`
	State     string `json:"state"`
}

type NormalizedField struct {
	State    string     `json:"state"`
	Value    string     `json:"value"`
	Trusted  bool       `json:"trusted"`
	Evidence []Evidence `json:"evidence"`
	Warnings []string   `json:"warnings"`
}

type NormalizedSnapshot struct {
	Version string                     `json:"version"`
	Raw     Snapshot                   `json:"raw"`
	Fields  map[string]NormalizedField `json:"fields"`
}

var attributeAliases = map[string]string{
	"brand": "brand", "thương hiệu": "brand", "thuong hieu": "brand", "nhãn hiệu": "brand",
	"model": "model", "mẫu mã": "model", "mau ma": "model", "mã mẫu": "model",
	"color": "color", "color family": "color", "colour": "color", "màu": "color", "màu sắc": "color", "mau sac": "color",
	"size": "size", "kích cỡ": "size", "kich co": "size", "kích thước": "size", "cỡ": "size",
	"pack": "pack", "pack size": "pack", "quy cách": "pack", "quy cach": "pack", "số lượng gói": "pack",
	"gtin": "gtin", "ean": "gtin", "upc": "gtin", "barcode": "gtin", "mã vạch": "gtin",
}
var colors = map[string]string{
	"white": "white", "trắng": "white", "trang": "white", "cream": "cream", "kem": "cream", "beige": "beige", "be": "beige",
	"navy": "navy", "navy blue": "navy", "xanh navy": "navy", "xanh than": "navy", "xanh dương đậm": "navy",
	"black": "black", "đen": "black", "den": "black", "red": "red", "đỏ": "red", "do": "red",
	"blue": "blue", "xanh dương": "blue", "green": "green", "xanh lá": "green",
}
var sizeSystems = map[string]string{"eu": "eu", "us": "us", "uk": "uk", "cm": "cm", "alpha": "alpha", "int": "alpha", "intl": "alpha", "international": "alpha", "one size": "one_size"}
var (
	gtinPattern  = regexp.MustCompile(`^(?:[0-9]{8}|[0-9]{12,14})$`)
	packPatterns = []*regexp.Regexp{regexp.MustCompile(`^([0-9]+)(?: chiếc| cái| pcs?| pieces?| units?)?$`), regexp.MustCompile(`^pack of ([0-9]+)$`), regexp.MustCompile(`^gói ([0-9]+) chiếc$`)}
	sizeLeader   = regexp.MustCompile(`^(?:size|cỡ|co)\s*[:=-]?\s*`)
	sizePrefix   = regexp.MustCompile(`^(eu|us|uk|cm)\s*[-:]?\s*([0-9]+(?:\.[0-9]+)?)$`)
	numericSize  = regexp.MustCompile(`^[0-9]+(?:\.[0-9]+)?$`)
	titleSize    = regexp.MustCompile(`(?:(?:size|cỡ|co)(?:\s*[:=]\s*|\s+)((?:(?:eu|us|uk|cm)\s*[-:]?\s*)?(?:[0-9]+(?:[.,][0-9]+)?|xxxl|xxl|xxs|xl|xs|s|m|l|free|one size))|((?:eu|us|uk|cm)\s*[-:]?\s*[0-9]+(?:[.,][0-9]+)?))`)
)

func fold(value string) string { return cases.Fold().String(norm.NFKC.String(value)) }

// Keep punctuation that can distinguish a model or negate/fractionate a count.
func literalText(value string) string { return strings.Join(strings.Fields(fold(value)), " ") }

func normalizedText(value string) string {
	var result strings.Builder
	for _, c := range fold(value) {
		if unicode.IsLetter(c) || unicode.IsNumber(c) || unicode.IsMark(c) {
			result.WriteRune(c)
		} else {
			result.WriteByte(' ')
		}
	}
	return strings.Join(strings.Fields(result.String()), " ")
}

func scalar(field string, a Attribute) (string, string) {
	if field == "model" || field == "pack" {
		value := literalText(a.Raw)
		if value == "" {
			return "", "missing"
		}
		if field == "model" {
			return value, "known"
		}
		for _, pattern := range packPatterns {
			match := pattern.FindStringSubmatch(value)
			if match != nil {
				count, err := strconv.Atoi(match[1])
				if err == nil && count > 0 && count <= 1000000 {
					return strconv.Itoa(count), "known"
				}
			}
		}
		return value, "ambiguous"
	}
	value := normalizedText(a.Raw)
	if value == "" {
		return "", "missing"
	}
	switch field {
	case "brand":
		return value, "known"
	case "color":
		if color, ok := colors[value]; ok {
			return color, "known"
		}
		return value, "ambiguous"
	case "gtin":
		var result strings.Builder
		for _, c := range norm.NFKC.String(a.Raw) {
			if !unicode.IsSpace(c) && c != '-' {
				result.WriteRune(c)
			}
		}
		digits := result.String()
		if gtinPattern.MatchString(digits) {
			sum, weight := 0, 3
			for i := len(digits) - 2; i >= 0; i-- {
				sum += int(digits[i]-'0') * weight
				weight = 4 - weight
			}
			if (sum+int(digits[len(digits)-1]-'0'))%10 == 0 {
				return strings.Repeat("0", 14-len(digits)) + digits, "known"
			}
		}
		return digits, "ambiguous"
	}
	size := strings.ReplaceAll(strings.TrimSpace(fold(a.Raw)), ",", ".")
	size = sizeLeader.ReplaceAllString(size, "")
	word := normalizedText(size)
	if word == "free" || word == "free size" || word == "freesize" || word == "one size" || word == "onesize" {
		if (word == "one size" || word == "onesize") && a.SizeState == "verified" && sizeSystems[normalizedText(a.System)] == "one_size" {
			return "one_size:one", "known"
		}
		return "convention:free", "ambiguous"
	}
	rawSystem := normalizedText(a.System)
	system := sizeSystems[rawSystem]
	if rawSystem != "" && system == "" {
		return value, "ambiguous"
	}
	if prefix := sizePrefix.FindStringSubmatch(size); prefix != nil {
		if system != "" && system != prefix[1] {
			return value, "ambiguous"
		}
		system, size = prefix[1], prefix[2]
	}
	if contains([]string{"xxs", "xs", "s", "m", "l", "xl", "xxl", "xxxl"}, size) {
		if system == "" || system == "alpha" {
			return "alpha:" + size, "known"
		}
		return value, "ambiguous"
	}
	if numericSize.MatchString(size) && contains([]string{"eu", "us", "uk", "cm"}, system) {
		parts := strings.SplitN(size, ".", 2)
		whole := strings.TrimLeft(parts[0], "0")
		if whole != "" {
			number := whole
			if len(parts) == 2 {
				if fraction := strings.TrimRight(parts[1], "0"); fraction != "" {
					number += "." + fraction
				}
			}
			return system + ":" + number, "known"
		}
	}
	return value, "ambiguous"
}

func contains(values []string, value string) bool {
	for _, item := range values {
		if item == value {
			return true
		}
	}
	return false
}
func wordRune(c rune) bool { return unicode.IsLetter(c) || unicode.IsNumber(c) || c == '_' }
func boundary(value string, start, end int) bool {
	if start > 0 {
		c, _ := utf8.DecodeLastRuneInString(value[:start])
		if wordRune(c) {
			return false
		}
	}
	if end < len(value) {
		c, _ := utf8.DecodeRuneInString(value[end:])
		if wordRune(c) {
			return false
		}
	}
	return true
}

func titleAttributes(title string) []Attribute {
	folded := " " + normalizedText(title) + " "
	aliases := make([]string, 0, len(colors))
	for alias := range colors {
		aliases = append(aliases, alias)
	}
	sort.Slice(aliases, func(i, j int) bool {
		a, b := utf8.RuneCountInString(aliases[i]), utf8.RuneCountInString(aliases[j])
		if a != b {
			return a > b
		}
		return aliases[i] < aliases[j]
	})
	occupied := [][2]int{}
	found := []Attribute{}
	for _, alias := range aliases {
		if contains([]string{"be", "do", "den", "trang"}, alias) {
			continue
		}
		for offset := 0; offset < len(folded); {
			index := strings.Index(folded[offset:], alias)
			if index < 0 {
				break
			}
			start := offset + index
			end := start + len(alias)
			offset = end
			if !boundary(folded, start, end) {
				continue
			}
			overlap := false
			for _, span := range occupied {
				if start < span[1] && span[0] < end {
					overlap = true
				}
			}
			if !overlap {
				occupied = append(occupied, [2]int{start, end})
				found = append(found, Attribute{Name: "color", Raw: alias, Source: "title"})
			}
		}
	}
	rawTitle := literalText(title)
	for _, match := range titleSize.FindAllStringSubmatchIndex(rawTitle, -1) {
		if !boundary(rawTitle, match[0], match[1]) {
			continue
		}
		start, end := match[2], match[3]
		if start < 0 {
			start, end = match[4], match[5]
		}
		found = append(found, Attribute{Name: "size", Raw: rawTitle[start:end], Source: "title"})
	}
	return found
}

func reliable(e Evidence, field string) bool {
	return e.State == "known" && e.Verified && contains([]string{"manual", "option", "catalog"}, e.Source) && (field != "size" || e.SizeState == "verified")
}
func incompatible(field, left, right string) bool {
	return left != right && (field != "size" || strings.SplitN(left, ":", 2)[0] == strings.SplitN(right, ":", 2)[0])
}

func NormalizeSnapshot(snapshot Snapshot) NormalizedSnapshot {
	attributes := append(append([]Attribute{}, snapshot.Attributes...), titleAttributes(snapshot.Title)...)
	fields := map[string]NormalizedField{}
	for _, field := range identityFields {
		evidence := []Evidence{}
		for _, a := range attributes {
			if attributeAliases[normalizedText(a.Name)] != field {
				continue
			}
			value, state := scalar(field, a)
			evidence = append(evidence, Evidence{a.Name, a.Raw, a.Source, a.Verified, a.System, a.SizeState, value, state})
		}
		rank := func(source string) int {
			if value, ok := sourceRank[source]; ok {
				return value
			}
			return -1
		}
		sort.SliceStable(evidence, func(i, j int) bool {
			a, b := evidence[i], evidence[j]
			if rank(a.Source) != rank(b.Source) {
				return rank(a.Source) > rank(b.Source)
			}
			for _, pair := range [][2]string{{a.Raw, b.Raw}, {a.Name, b.Name}, {a.System, b.System}, {a.SizeState, b.SizeState}} {
				if pair[0] != pair[1] {
					return pair[0] < pair[1]
				}
			}
			return !a.Verified && b.Verified
		})
		result := NormalizedField{State: "missing", Evidence: evidence, Warnings: []string{}}
		values := map[string]bool{}
		ambiguous, title, option := false, false, false
		for _, e := range evidence {
			if e.State == "missing" {
				continue
			}
			if result.State == "missing" {
				result.State, result.Value = e.State, e.Value
			}
			values[e.Value] = true
			ambiguous = ambiguous || e.State == "ambiguous"
			title = title || e.Source == "title"
			option = option || e.Source == "option"
		}
		if len(values) > 1 || ambiguous {
			result.State = "ambiguous"
		}
		if len(values) > 1 {
			result.Warnings = append(result.Warnings, "ATTRIBUTE_EVIDENCE_CONFLICT")
			if title && option {
				result.Warnings = append(result.Warnings, "TITLE_OPTION_CONFLICT")
			}
		}
		if field == "gtin" && ambiguous {
			result.Warnings = append(result.Warnings, "INVALID_GTIN")
		}
		for _, e := range evidence {
			if result.State == "known" && e.Value == result.Value && reliable(e, field) {
				result.Trusted = true
			}
		}
		fields[field] = result
	}
	snapshot.Attributes = append([]Attribute{}, snapshot.Attributes...)
	snapshot.Images = append([]string{}, snapshot.Images...)
	return NormalizedSnapshot{NormalizationVersion, snapshot, fields}
}
