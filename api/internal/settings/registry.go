package settings

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"regexp"
	"strconv"
	"unicode/utf8"
)

const (
	KeyMaxRentalDays        = "booking.max_rental_days"
	KeyHoldMinutes          = "booking.hold_minutes"
	KeyCodePrefix           = "booking.code_prefix"
	KeyFullRefundMinDays    = "refund.full_min_days_before"
	KeyFullRefundPercent    = "refund.full_percent"
	KeyPartialRefundPercent = "refund.partial_percent"
	KeyCommissionRateBps    = "commission.rate_bps"
	KeyCommissionFlatFee    = "commission.flat_fee"
	KeyCommissionDueDays    = "commission.due_days"
	KeyDriverDailyWage      = "driver.daily_wage"
	KeyEmailFooter          = "email.footer"
	KeyMemberDeposit        = "booking.member_deposit"
	KeyPartnerName          = "general.partner_name"
	KeyPartnerAddress       = "general.address"
	KeyPartnerPhone         = "general.phone"
	KeyPartnerEmail         = "general.email"
)

const (
	KindInteger = "integer"
	KindText    = "text"
)

type Definition struct {
	Key         string
	Kind        string
	Default     any
	Min         int
	Max         int
	MaxLength   int
	Pattern     *regexp.Regexp
	Description string
}

type Setting struct {
	Key         string `json:"key"`
	Type        string `json:"type"`
	Value       any    `json:"value"`
	Default     any    `json:"default"`
	Min         *int   `json:"min,omitempty"`
	Max         *int   `json:"max,omitempty"`
	MaxLength   *int   `json:"max_length,omitempty"`
	Pattern     string `json:"pattern,omitempty"`
	Description string `json:"description"`
}

type Values map[string]any

var definitions = []Definition{
	integer(KeyMaxRentalDays, 30, 1, 365, "Longest rental a customer can book, in days"),
	integer(KeyHoldMinutes, 15, 1, 1440, "Minutes a new booking is held while waiting for payment"),
	text(KeyCodePrefix, "RC", 6, `^[A-Z0-9]{2,6}$`, "Letters and digits a new booking code starts with; codes already issued keep theirs"),
	integer(KeyMemberDeposit, 1000000, 0, 100000000, "Deposit in rupiah a self-drive renter who is not a member leaves at pickup; 0 asks for none"),
	integer(KeyFullRefundMinDays, 3, 1, 365, "A cancellation at least this many days before the start gets the full refund percent"),
	integer(KeyFullRefundPercent, 100, 0, 100, "Refund percent for a cancellation made early enough"),
	integer(KeyPartialRefundPercent, 50, 0, 100, "Refund percent for a later cancellation, until the day before the start; it cannot exceed the full refund percent"),
	integer(KeyCommissionRateBps, 0, 0, 10000, "Platform commission on each payment received, in basis points (100 = 1%)"),
	integer(KeyCommissionFlatFee, 0, 0, 1000000000, "Flat platform commission added to each payment received, in rupiah; the commission never exceeds the payment"),
	integer(KeyCommissionDueDays, 14, 0, 365, "Days after a commission statement is issued that it falls due; 0 means due on the day it is issued"),
	integer(KeyDriverDailyWage, 0, 0, 10000000, "Default daily wage in rupiah paid to a driver per rental day when the driver has no custom rate"),
	text(KeyEmailFooter, "", 200, `^[^\x00-\x1f\x7f]*$`, "One line added at the end of every email the API sends, such as the partner's name and address; empty adds nothing"),
	text(KeyPartnerName, "", 100, `^[^\x00-\x1f\x7f]*$`, "The name of the rental business, shown to customers; empty shows the product name"),
	text(KeyPartnerAddress, "", 200, `^[^\x00-\x1f\x7f]*$`, "The business address, in one line; empty shows none"),
	text(KeyPartnerPhone, "", 30, `^[0-9+() -]*$`, "The business phone number, digits with an optional plus, spaces, dashes or brackets"),
	text(KeyPartnerEmail, "", 100, `^([^\s@]+@[^\s@]+\.[^\s@]+)?$`, "The business contact email; empty shows none"),
}

func (v Values) Int(key string) int {
	number, _ := v[key].(int)
	return number
}

func (v Values) Text(key string) string {
	text, _ := v[key].(string)
	return text
}

func Definitions() []Definition {
	return append([]Definition(nil), definitions...)
}

func Normalize(raw map[string]any) (Values, map[string]string) {
	values, problems := Values{}, map[string]string{}
	for key, given := range raw {
		definition, known := definitionOf(key)
		if !known {
			problems[key] = "unknown setting"
			continue
		}
		value, problem := convert(definition, given)
		if problem == "" {
			problem = check(definition, value)
		}
		if problem != "" {
			problems[key] = problem
			continue
		}
		values[key] = value
	}
	return values, problems
}

func Validate(raw map[string]any) map[string]string {
	values, problems := Normalize(raw)
	if len(problems) > 0 {
		return problems
	}
	return checkCombination(effective(values))
}

func Describe(values Values) []Setting {
	list := make([]Setting, 0, len(definitions))
	for _, definition := range definitions {
		setting := Setting{
			Key: definition.Key, Type: definition.Kind, Value: values[definition.Key],
			Default: definition.Default, Description: definition.Description,
		}
		if definition.Kind == KindInteger {
			setting.Min, setting.Max = &definition.Min, &definition.Max
		} else {
			setting.MaxLength, setting.Pattern = &definition.MaxLength, definition.Pattern.String()
		}
		list = append(list, setting)
	}
	return list
}

func integer(key string, value, min, max int, description string) Definition {
	return Definition{Key: key, Kind: KindInteger, Default: value, Min: min, Max: max, Description: description}
}

func text(key, value string, maxLength int, pattern, description string) Definition {
	return Definition{Key: key, Kind: KindText, Default: value, MaxLength: maxLength, Pattern: regexp.MustCompile(pattern), Description: description}
}

func definitionOf(key string) (Definition, bool) {
	for _, definition := range definitions {
		if definition.Key == key {
			return definition, true
		}
	}
	return Definition{}, false
}

func defaults() Values {
	values := make(Values, len(definitions))
	for _, definition := range definitions {
		values[definition.Key] = definition.Default
	}
	return values
}

func effective(overrides Values) Values {
	values := defaults()
	for key, value := range overrides {
		if _, known := values[key]; known {
			values[key] = value
		}
	}
	return values
}

func convert(definition Definition, given any) (any, string) {
	if definition.Kind == KindText {
		if text, ok := given.(string); ok {
			return text, ""
		}
		return nil, "must be text"
	}
	switch number := given.(type) {
	case int:
		return number, ""
	case int64:
		return int(number), ""
	case float64:
		if number == math.Trunc(number) && math.Abs(number) < 1<<53 {
			return int(number), ""
		}
	case json.Number:
		if parsed, err := strconv.Atoi(number.String()); err == nil {
			return parsed, ""
		}
	}
	return nil, "must be a whole number"
}

func check(definition Definition, value any) string {
	if definition.Kind == KindText {
		text := value.(string)
		if utf8.RuneCountInString(text) > definition.MaxLength {
			return fmt.Sprintf("must be at most %d characters", definition.MaxLength)
		}
		if !definition.Pattern.MatchString(text) {
			return "has a format that is not allowed: " + definition.Pattern.String()
		}
		return ""
	}
	if number := value.(int); number < definition.Min || number > definition.Max {
		return fmt.Sprintf("must be between %d and %d", definition.Min, definition.Max)
	}
	return ""
}

func checkCombination(values Values) map[string]string {
	problems := map[string]string{}
	if values.Int(KeyPartialRefundPercent) > values.Int(KeyFullRefundPercent) {
		problems[KeyPartialRefundPercent] = "must not exceed " + KeyFullRefundPercent
	}
	return problems
}

func merged(current, changes Values) Values {
	values := maps.Clone(current)
	maps.Copy(values, changes)
	return values
}

func encode(value any) string {
	if number, ok := value.(int); ok {
		return strconv.Itoa(number)
	}
	return value.(string)
}

func decode(definition Definition, stored string) (any, bool) {
	if definition.Kind == KindText {
		return stored, true
	}
	number, err := strconv.Atoi(stored)
	return number, err == nil
}
