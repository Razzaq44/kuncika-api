package settings

import (
	"fmt"
	"maps"
)

const (
	KeyMaxRentalDays        = "booking.max_rental_days"
	KeyHoldMinutes          = "booking.hold_minutes"
	KeyFullRefundMinDays    = "refund.full_min_days_before"
	KeyFullRefundPercent    = "refund.full_percent"
	KeyPartialRefundPercent = "refund.partial_percent"
	KeyCommissionRateBps    = "commission.rate_bps"
	KeyCommissionFlatFee    = "commission.flat_fee"
)

type Definition struct {
	Key         string `json:"key"`
	Default     int    `json:"default"`
	Min         int    `json:"min"`
	Max         int    `json:"max"`
	Description string `json:"description"`
}

type Setting struct {
	Definition
	Value int `json:"value"`
}

var definitions = []Definition{
	{KeyMaxRentalDays, 30, 1, 365, "Longest rental a customer can book, in days"},
	{KeyHoldMinutes, 15, 1, 1440, "Minutes a new booking is held while waiting for payment"},
	{KeyFullRefundMinDays, 3, 1, 365, "A cancellation at least this many days before the start gets the full refund percent"},
	{KeyFullRefundPercent, 100, 0, 100, "Refund percent for a cancellation made early enough"},
	{KeyPartialRefundPercent, 50, 0, 100, "Refund percent for a later cancellation, until the day before the start; it cannot exceed the full refund percent"},
	{KeyCommissionRateBps, 0, 0, 10000, "Platform commission on each payment received, in basis points (100 = 1%)"},
	{KeyCommissionFlatFee, 0, 0, 1000000000, "Flat platform commission added to each payment received, in rupiah; the commission never exceeds the payment"},
}

func Definitions() []Definition {
	return append([]Definition(nil), definitions...)
}

func definitionOf(key string) (Definition, bool) {
	for _, definition := range definitions {
		if definition.Key == key {
			return definition, true
		}
	}
	return Definition{}, false
}

func defaults() map[string]int {
	values := make(map[string]int, len(definitions))
	for _, definition := range definitions {
		values[definition.Key] = definition.Default
	}
	return values
}

func effective(overrides map[string]int) map[string]int {
	values := defaults()
	for key, value := range overrides {
		if _, known := values[key]; known {
			values[key] = value
		}
	}
	return values
}

func checkRange(definition Definition, value int) string {
	if value < definition.Min || value > definition.Max {
		return fmt.Sprintf("must be between %d and %d", definition.Min, definition.Max)
	}
	return ""
}

func checkCombination(values map[string]int) map[string]string {
	problems := map[string]string{}
	if values[KeyPartialRefundPercent] > values[KeyFullRefundPercent] {
		problems[KeyPartialRefundPercent] = "must not exceed " + KeyFullRefundPercent
	}
	return problems
}

func merged(current, changes map[string]int) map[string]int {
	values := maps.Clone(current)
	maps.Copy(values, changes)
	return values
}

func Validate(values map[string]int) map[string]string {
	problems := map[string]string{}
	for key, value := range values {
		definition, known := definitionOf(key)
		switch {
		case !known:
			problems[key] = "unknown setting"
		case checkRange(definition, value) != "":
			problems[key] = checkRange(definition, value)
		}
	}
	if len(problems) > 0 {
		return problems
	}
	return checkCombination(effective(values))
}
