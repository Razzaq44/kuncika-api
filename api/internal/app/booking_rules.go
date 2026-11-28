package app

import (
	"context"

	"go-rent/api/internal/booking"
	"go-rent/api/internal/settings"
)

type bookingRules struct {
	settings *settings.Service
}

func (b bookingRules) BookingRules(ctx context.Context) (booking.Rules, error) {
	values, err := b.settings.Values(ctx)
	if err != nil {
		return booking.Rules{}, err
	}
	return booking.Rules{
		MaxRentalDays:        values[settings.KeyMaxRentalDays],
		HoldMinutes:          values[settings.KeyHoldMinutes],
		FullRefundMinDays:    values[settings.KeyFullRefundMinDays],
		FullRefundPercent:    values[settings.KeyFullRefundPercent],
		PartialRefundPercent: values[settings.KeyPartialRefundPercent],
	}, nil
}
