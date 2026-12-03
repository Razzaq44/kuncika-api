package app

import (
	"context"
	"log"

	"go-rent/api/internal/booking"
	"go-rent/api/internal/commission"
	"go-rent/api/internal/mailer"
	"go-rent/api/internal/member"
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
		MaxRentalDays:        values.Int(settings.KeyMaxRentalDays),
		HoldMinutes:          values.Int(settings.KeyHoldMinutes),
		FullRefundMinDays:    values.Int(settings.KeyFullRefundMinDays),
		FullRefundPercent:    values.Int(settings.KeyFullRefundPercent),
		PartialRefundPercent: values.Int(settings.KeyPartialRefundPercent),
		CodePrefix:           values.Text(settings.KeyCodePrefix),
		MemberDeposit:        int64(values.Int(settings.KeyMemberDeposit)),
	}, nil
}

type commissionRules struct {
	settings *settings.Service
}

func (c commissionRules) CommissionRule(ctx context.Context) (commission.Rule, error) {
	values, err := c.settings.Values(ctx)
	if err != nil {
		return commission.Rule{}, err
	}
	return commission.Rule{
		RateBps: values.Int(settings.KeyCommissionRateBps),
		FlatFee: int64(values.Int(settings.KeyCommissionFlatFee)),
	}, nil
}

func emailFooter(service *settings.Service) mailer.FooterSource {
	return func(ctx context.Context) string {
		values, err := service.Values(ctx)
		if err != nil {
			log.Printf("email footer: %v", err)
			return ""
		}
		return values.Text(settings.KeyEmailFooter)
	}
}

func commissionDueDays(service *settings.Service) commission.DueDaysSource {
	return func(ctx context.Context) (int, error) {
		values, err := service.Values(ctx)
		if err != nil {
			return 0, err
		}
		return values.Int(settings.KeyCommissionDueDays), nil
	}
}

func memberDeposit(service *settings.Service) member.DepositSource {
	return func(ctx context.Context) (int64, error) {
		values, err := service.Values(ctx)
		if err != nil {
			return 0, err
		}
		return int64(values.Int(settings.KeyMemberDeposit)), nil
	}
}
