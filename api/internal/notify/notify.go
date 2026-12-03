package notify

import (
	"context"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"go-rent/api/internal/mailer"
)

type Notifier struct {
	db     *pgxpool.Pool
	sender mailer.Sender
}

type bookingMail struct {
	email    string
	fullName string
	code     string
	car      string
	start    time.Time
	end      time.Time
	days     int
	total    int64
	paid     bool
}

func New(db *pgxpool.Pool, sender mailer.Sender) *Notifier {
	return &Notifier{db: db, sender: sender}
}

func (n *Notifier) BookingConfirmed(ctx context.Context, bookingID int64) {
	booking, err := n.load(ctx, bookingID)
	if err != nil {
		log.Printf("notify: load booking %d: %v", bookingID, err)
		return
	}
	n.send(booking, fmt.Sprintf("Your booking %s is confirmed", booking.code), fmt.Sprintf(
		"Hello %s,\n\nWe received your payment and your booking is confirmed.\n\n%s\nTotal paid: %s\n",
		booking.fullName, booking.summary(), formatRupiah(booking.total)))
}

func (n *Notifier) BookingCancelled(ctx context.Context, bookingID int64, refund int64) {
	booking, err := n.load(ctx, bookingID)
	if err != nil {
		log.Printf("notify: load booking %d: %v", bookingID, err)
		return
	}
	n.send(booking, fmt.Sprintf("Your booking %s was cancelled", booking.code), fmt.Sprintf(
		"Hello %s,\n\nYour booking was cancelled.\n\n%s\n%s",
		booking.fullName, booking.summary(), refundLine(booking.paid, refund)))
}

func (n *Notifier) load(ctx context.Context, bookingID int64) (bookingMail, error) {
	var booking bookingMail
	var brand, model string
	err := n.db.QueryRow(ctx,
		`SELECT u.email, u.full_name, b.code, c.brand, c.model, lower(b.period), upper(b.period), b.days, b.total_amount,
		        EXISTS (SELECT 1 FROM payments p WHERE p.booking_id = b.id AND p.status IN ('paid', 'refunded'))
		 FROM bookings b
		 JOIN users u ON u.id = b.user_id
		 JOIN cars c ON c.id = b.car_id
		 WHERE b.id = $1`, bookingID).
		Scan(&booking.email, &booking.fullName, &booking.code, &brand, &model,
			&booking.start, &booking.end, &booking.days, &booking.total, &booking.paid)
	booking.car = brand + " " + model
	return booking, err
}

func (n *Notifier) send(booking bookingMail, subject, text string) {
	if n.sender == nil {
		return
	}
	mailer.Dispatch(n.sender, mailer.Message{To: booking.email, Subject: subject, Text: text})
}

func (b bookingMail) summary() string {
	return fmt.Sprintf("Booking: %s\nCar: %s\nPickup: %s\nReturn: %s (%d days)\n",
		b.code, b.car, b.start.Format("2 Jan 2006"), b.end.Format("2 Jan 2006"), b.days)
}

func refundLine(paid bool, refund int64) string {
	switch {
	case !paid:
		return ""
	case refund > 0:
		return "Refund: " + formatRupiah(refund) + ". Our team will process it.\n"
	}
	return "No refund applies under the cancellation policy.\n"
}

func formatRupiah(amount int64) string {
	digits := strconv.FormatInt(amount, 10)
	var grouped []string
	for len(digits) > 3 {
		grouped = append([]string{digits[len(digits)-3:]}, grouped...)
		digits = digits[:len(digits)-3]
	}
	return "IDR " + strings.Join(append([]string{digits}, grouped...), ",")
}

func (n *Notifier) MembershipChanged(ctx context.Context, userID int64, status, note string) {
	subjects := map[string]string{
		"survey":   "Your membership survey is today",
		"active":   "You are now a member",
		"rejected": "Your membership application was not approved",
	}
	texts := map[string]string{
		"survey":   "Our team will visit you today to survey your membership application. Please be reachable at the phone number you gave.",
		"active":   "Your membership is active. You no longer need to leave a deposit when you pick up a car.",
		"rejected": "We could not approve your membership application. You can correct it and apply again.",
	}
	subject, wanted := subjects[status]
	if !wanted || n.sender == nil {
		return
	}
	var email, fullName string
	if err := n.db.QueryRow(ctx, `SELECT email, full_name FROM users WHERE id = $1`, userID).Scan(&email, &fullName); err != nil {
		log.Printf("notify: load user %d: %v", userID, err)
		return
	}
	text := texts[status]
	if note != "" {
		label := "Note from our team: "
		if status == "rejected" {
			label = "Reason: "
		}
		text += "\n\n" + label + note
	}
	mailer.Dispatch(n.sender, mailer.Message{To: email, Subject: subject, Text: "Hello " + fullName + ",\n\n" + text + "\n"})
}

func (n *Notifier) MembershipSubmitted(ctx context.Context, userID int64) {
	if n.sender == nil {
		return
	}
	var email, fullName string
	if err := n.db.QueryRow(ctx, `SELECT email, full_name FROM users WHERE id = $1`, userID).Scan(&email, &fullName); err != nil {
		log.Printf("notify: load applicant %d: %v", userID, err)
		return
	}
	rows, err := n.db.Query(ctx,
		`SELECT DISTINCT email
		 FROM users
		 WHERE email_verified_at IS NOT NULL
		   AND (role = 'superadmin' OR role IN (SELECT role FROM role_permissions WHERE permission = 'member.review'))`)
	if err != nil {
		log.Printf("notify: load membership reviewers: %v", err)
		return
	}
	defer rows.Close()
	subject := fmt.Sprintf("New membership application from %s", fullName)
	text := fmt.Sprintf("Hello,\n\n%s (%s) sent a membership application for review.\n", fullName, email)
	for rows.Next() {
		var to string
		if err := rows.Scan(&to); err != nil {
			log.Printf("notify: scan reviewer email: %v", err)
			return
		}
		mailer.Dispatch(n.sender, mailer.Message{To: to, Subject: subject, Text: text})
	}
}
