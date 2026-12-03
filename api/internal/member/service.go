package member

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"go-rent/api/internal/platform"
)

const (
	maxDocumentBytes = 5 << 20
	storageTimeout   = 20 * time.Second
)

var (
	documentKinds   = []string{"ktp", "kk", "sim", "selfie", "residence", "job"}
	documentContent = map[string]string{"image/jpeg": "jpg", "image/png": "png", "image/webp": "webp"}
	sixteenDigits   = regexp.MustCompile(`^[0-9]{16}$`)
	phonePattern    = regexp.MustCompile(`^\+?[0-9][0-9 -]{7,18}$`)

	errInvalidState       = platform.NewError(http.StatusConflict, "invalid_state", "The membership status does not allow this action")
	errEmailNotVerified   = platform.NewError(http.StatusForbidden, "email_not_verified", "Verify your email address before applying")
	errStorageUnavailable = platform.NewError(http.StatusServiceUnavailable, "storage_unavailable", "File storage is not configured")
	errStorageFailed      = platform.NewError(http.StatusBadGateway, "storage_error", "The file storage did not accept the upload")
	errTooLarge           = platform.NewError(http.StatusRequestEntityTooLarge, "file_too_large", "The image must be 5 MB or smaller")
	errNoDocument         = platform.NewError(http.StatusNotFound, "document_missing", "No file has been uploaded yet")
)

var actions = map[string]struct {
	from      []string
	to        string
	needsNote bool
}{
	"survey":       {from: []string{"submitted"}, to: "survey"},
	"verification": {from: []string{"survey"}, to: "verification"},
	"approve":      {from: []string{"verification"}, to: "active"},
	"reject":       {from: []string{"submitted", "survey", "verification"}, to: "rejected", needsNote: true},
	"revoke":       {from: []string{"active"}, to: "revoked", needsNote: true},
}

type Storage interface {
	Upload(ctx context.Context, objectPath, contentType string, data []byte) (string, error)
	Download(ctx context.Context, objectPath string) ([]byte, string, error)
	Delete(ctx context.Context, objectPath string) error
}

type Notifier interface {
	MembershipChanged(ctx context.Context, userID int64, status, note string)
	MembershipSubmitted(ctx context.Context, userID int64)
}

type DepositSource func(ctx context.Context) (int64, error)

type Documents struct {
	KTP       bool `json:"ktp"`
	KK        bool `json:"kk"`
	SIM       bool `json:"sim"`
	Selfie    bool `json:"selfie"`
	Residence bool `json:"residence"`
	Job       bool `json:"job"`
}

type Event struct {
	Status    string    `json:"status"`
	Note      *string   `json:"note"`
	CreatedAt time.Time `json:"created_at"`
}

type Application struct {
	Status            string     `json:"status"`
	NIK               *string    `json:"nik"`
	KKNumber          *string    `json:"kk_number"`
	KTPAddress        *string    `json:"ktp_address"`
	DomicileAddress   *string    `json:"domicile_address"`
	Phone             *string    `json:"phone"`
	Reason            *string    `json:"reason"`
	SubmittedAt       *time.Time `json:"submitted_at"`
	DecidedAt         *time.Time `json:"decided_at"`
	Documents         Documents  `json:"documents"`
	ResidenceRequired bool       `json:"residence_required"`
	Events            []Event    `json:"events"`
}

type MyMembership struct {
	Application
	DepositAmount int64 `json:"deposit_amount"`
}

type Applicant struct {
	ID       string `json:"id"`
	FullName string `json:"full_name"`
	Email    string `json:"email"`
}

type AdminMembership struct {
	ID        string    `json:"id"`
	Applicant Applicant `json:"applicant"`
	Application
}

type ListItem struct {
	ID          string     `json:"id"`
	Status      string     `json:"status"`
	Applicant   Applicant  `json:"applicant"`
	Phone       *string    `json:"phone"`
	SubmittedAt *time.Time `json:"submitted_at"`
}

type DetailsInput struct {
	NIK             string `json:"nik" binding:"required"`
	KKNumber        string `json:"kk_number" binding:"required"`
	KTPAddress      string `json:"ktp_address" binding:"required"`
	DomicileAddress string `json:"domicile_address" binding:"required"`
	Phone           string `json:"phone" binding:"required"`
}

type DecisionInput struct {
	Action string  `json:"action" binding:"required,oneof=survey verification approve reject revoke"`
	Note   *string `json:"note" binding:"omitempty,max=500"`
}

type ListQuery struct {
	Status  *string `form:"status" binding:"omitempty,oneof=submitted survey verification active rejected revoked"`
	Query   *string `form:"q" binding:"omitempty,max=100"`
	Page    int     `form:"page,default=1" binding:"gte=1"`
	PerPage int     `form:"per_page,default=20" binding:"gte=1,lte=100"`
}

type record struct {
	id        int64
	publicID  string
	userID    int64
	applicant Applicant
	paths     map[string]*string
	Application
}

type Service struct {
	db       *pgxpool.Pool
	storage  Storage
	notifier Notifier
	deposit  DepositSource
}

func NewService(db *pgxpool.Pool, storage Storage, notifier Notifier, deposit DepositSource) *Service {
	return &Service{db: db, storage: storage, notifier: notifier, deposit: deposit}
}

func (s *Service) Mine(ctx context.Context, userID int64) (MyMembership, error) {
	found, err := s.find(ctx, "m.user_id = $1", userID)
	if errors.Is(err, platform.ErrNotFound) {
		found = record{Application: Application{Status: "draft", Events: []Event{}}}
	} else if err != nil {
		return MyMembership{}, err
	}
	amount, err := s.deposit(ctx)
	if err != nil {
		return MyMembership{}, err
	}
	return MyMembership{Application: found.Application, DepositAmount: amount}, nil
}

func (s *Service) SaveDetails(ctx context.Context, userID int64, input DetailsInput) (MyMembership, error) {
	nik, kk := strings.TrimSpace(input.NIK), strings.TrimSpace(input.KKNumber)
	ktpAddress, domicile := strings.TrimSpace(input.KTPAddress), strings.TrimSpace(input.DomicileAddress)
	phone := strings.TrimSpace(input.Phone)
	problems := gin.H{}
	if !sixteenDigits.MatchString(nik) {
		problems["nik"] = "must be 16 digits"
	}
	if !sixteenDigits.MatchString(kk) {
		problems["kk_number"] = "must be 16 digits"
	}
	for field, address := range map[string]string{"ktp_address": ktpAddress, "domicile_address": domicile} {
		if length := utf8.RuneCountInString(address); length < 10 || length > 300 {
			problems[field] = "must be 10 to 300 characters"
		}
	}
	if !phonePattern.MatchString(phone) {
		problems["phone"] = "must be a phone number"
	}
	if len(problems) > 0 {
		return MyMembership{}, platform.InvalidRequest(problems)
	}
	tag, err := s.db.Exec(ctx,
		`INSERT INTO memberships (user_id, nik, kk_number, ktp_address, domicile_address, phone) VALUES ($1, $2, $3, $4, $5, $6)
		 ON CONFLICT (user_id) DO UPDATE SET nik = $2, kk_number = $3, ktp_address = $4, domicile_address = $5, phone = $6, updated_at = now()
		 WHERE memberships.status IN ('draft', 'rejected', 'revoked')`,
		userID, nik, kk, ktpAddress, domicile, phone)
	if err != nil {
		return MyMembership{}, err
	}
	if tag.RowsAffected() == 0 {
		return MyMembership{}, errInvalidState
	}
	return s.Mine(ctx, userID)
}

func (s *Service) UploadDocument(ctx context.Context, userID int64, kind string, data []byte) (MyMembership, error) {
	if s.storage == nil {
		return MyMembership{}, errStorageUnavailable
	}
	if len(data) == 0 {
		return MyMembership{}, platform.InvalidRequest(gin.H{"file": "required"})
	}
	if len(data) > maxDocumentBytes {
		return MyMembership{}, errTooLarge
	}
	contentType := http.DetectContentType(data)
	extension, allowed := documentContent[contentType]
	if !allowed {
		return MyMembership{}, platform.InvalidRequest(gin.H{"file": "must be a JPEG, PNG or WebP image"})
	}
	if _, err := s.db.Exec(ctx, `INSERT INTO memberships (user_id) VALUES ($1) ON CONFLICT (user_id) DO NOTHING`, userID); err != nil {
		return MyMembership{}, err
	}
	found, err := s.find(ctx, "m.user_id = $1", userID)
	if err != nil {
		return MyMembership{}, err
	}
	if !editable(found.Status) {
		return MyMembership{}, errInvalidState
	}
	suffix := make([]byte, 12)
	if _, err := rand.Read(suffix); err != nil {
		return MyMembership{}, err
	}
	objectPath := fmt.Sprintf("members/%s/%s-%s.%s", found.publicID, kind, hex.EncodeToString(suffix), extension)
	if _, err := s.storage.Upload(ctx, objectPath, contentType, data); err != nil {
		log.Printf("upload %s of membership %s: %v", kind, found.publicID, err)
		return MyMembership{}, errStorageFailed
	}
	// kind is one of documentKinds, checked by the handler, so it is safe in the column name.
	tag, err := s.db.Exec(ctx,
		`UPDATE memberships SET `+kind+`_path = $2, updated_at = now() WHERE id = $1 AND status IN ('draft', 'rejected', 'revoked')`,
		found.id, objectPath)
	if err != nil || tag.RowsAffected() == 0 {
		s.remove(ctx, objectPath)
		if err != nil {
			return MyMembership{}, err
		}
		return MyMembership{}, errInvalidState
	}
	if previous := found.paths[kind]; previous != nil {
		s.remove(ctx, *previous)
	}
	return s.Mine(ctx, userID)
}

func (s *Service) Submit(ctx context.Context, userID int64) (MyMembership, error) {
	var verified bool
	if err := s.db.QueryRow(ctx, `SELECT email_verified_at IS NOT NULL FROM users WHERE id = $1`, userID).Scan(&verified); err != nil {
		return MyMembership{}, err
	}
	if !verified {
		return MyMembership{}, errEmailNotVerified
	}
	found, err := s.find(ctx, "m.user_id = $1", userID)
	if errors.Is(err, platform.ErrNotFound) {
		return MyMembership{}, platform.InvalidRequest(gin.H{"nik": "fill in the application first"})
	}
	if err != nil {
		return MyMembership{}, err
	}
	if !editable(found.Status) {
		return MyMembership{}, errInvalidState
	}
	missing := gin.H{}
	if found.NIK == nil {
		missing["nik"] = "fill in the application first"
	}
	for _, kind := range documentKinds {
		if found.paths[kind] == nil && (kind != "residence" || found.ResidenceRequired) {
			missing[kind] = "upload this document"
		}
	}
	if len(missing) > 0 {
		return MyMembership{}, platform.InvalidRequest(missing)
	}
	if err := s.move(ctx, found.id, userID, []string{found.Status}, "submitted", nil); err != nil {
		return MyMembership{}, err
	}
	if s.notifier != nil {
		s.notifier.MembershipSubmitted(ctx, userID)
	}
	return s.Mine(ctx, userID)
}

func (s *Service) MyDocument(ctx context.Context, userID int64, kind string) ([]byte, string, error) {
	found, err := s.find(ctx, "m.user_id = $1", userID)
	if errors.Is(err, platform.ErrNotFound) {
		return nil, "", errNoDocument
	}
	if err != nil {
		return nil, "", err
	}
	return s.download(ctx, found, kind)
}

func (s *Service) List(ctx context.Context, query ListQuery) ([]ListItem, int, error) {
	const where = `m.status <> 'draft' AND ($1::text IS NULL OR m.status = $1)
		AND ($2::text IS NULL OR strpos(lower(u.full_name || ' ' || u.email || ' ' || coalesce(m.phone, '')), lower($2)) > 0)`
	var search *string
	if query.Query != nil && strings.TrimSpace(*query.Query) != "" {
		trimmed := strings.TrimSpace(*query.Query)
		search = &trimmed
	}
	var total int
	if err := s.db.QueryRow(ctx, `SELECT count(*) FROM memberships m JOIN users u ON u.id = m.user_id WHERE `+where, query.Status, search).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.Query(ctx,
		`SELECT m.public_id::text, m.status, u.public_id::text, u.full_name, u.email, m.phone, m.submitted_at
		 FROM memberships m JOIN users u ON u.id = m.user_id
		 WHERE `+where+`
		 ORDER BY m.submitted_at DESC, m.id DESC LIMIT $3 OFFSET $4`,
		query.Status, search, query.PerPage, (query.Page-1)*query.PerPage)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	items := []ListItem{}
	for rows.Next() {
		var item ListItem
		if err := rows.Scan(&item.ID, &item.Status, &item.Applicant.ID, &item.Applicant.FullName, &item.Applicant.Email, &item.Phone, &item.SubmittedAt); err != nil {
			return nil, 0, err
		}
		items = append(items, item)
	}
	return items, total, rows.Err()
}

func (s *Service) Detail(ctx context.Context, publicID string) (AdminMembership, error) {
	found, err := s.submitted(ctx, publicID)
	if err != nil {
		return AdminMembership{}, err
	}
	return AdminMembership{ID: found.publicID, Applicant: found.applicant, Application: found.Application}, nil
}

func (s *Service) Document(ctx context.Context, publicID, kind string) ([]byte, string, error) {
	found, err := s.submitted(ctx, publicID)
	if err != nil {
		return nil, "", err
	}
	return s.download(ctx, found, kind)
}

func (s *Service) Decide(ctx context.Context, publicID string, adminID int64, input DecisionInput) (AdminMembership, error) {
	action := actions[input.Action]
	var note *string
	var text string
	if input.Note != nil {
		if text = strings.TrimSpace(*input.Note); text != "" {
			note = &text
		}
	}
	if action.needsNote && note == nil {
		return AdminMembership{}, platform.InvalidRequest(gin.H{"note": "write the reason"})
	}
	found, err := s.submitted(ctx, publicID)
	if err != nil {
		return AdminMembership{}, err
	}
	if err := s.move(ctx, found.id, adminID, action.from, action.to, note); err != nil {
		return AdminMembership{}, err
	}
	if s.notifier != nil {
		s.notifier.MembershipChanged(ctx, found.userID, action.to, text)
	}
	return s.Detail(ctx, publicID)
}

func (s *Service) submitted(ctx context.Context, publicID string) (record, error) {
	found, err := s.find(ctx, "m.public_id = $1", publicID)
	if err == nil && found.Status == "draft" {
		return record{}, platform.ErrNotFound
	}
	return found, err
}

func (s *Service) find(ctx context.Context, condition string, argument any) (record, error) {
	var found record
	var ktp, kk, sim, selfie, residence, job *string
	err := s.db.QueryRow(ctx,
		`SELECT m.id, m.public_id::text, m.user_id, u.public_id::text, u.full_name, u.email,
		        m.status, m.nik, m.kk_number, m.ktp_address, m.domicile_address, m.phone, m.reason, m.submitted_at, m.decided_at,
		        m.ktp_path, m.kk_path, m.sim_path, m.selfie_path, m.residence_path, m.job_path
		 FROM memberships m JOIN users u ON u.id = m.user_id
		 WHERE `+condition, argument).
		Scan(&found.id, &found.publicID, &found.userID, &found.applicant.ID, &found.applicant.FullName, &found.applicant.Email,
			&found.Status, &found.NIK, &found.KKNumber, &found.KTPAddress, &found.DomicileAddress, &found.Phone, &found.Reason, &found.SubmittedAt, &found.DecidedAt,
			&ktp, &kk, &sim, &selfie, &residence, &job)
	if errors.Is(err, pgx.ErrNoRows) {
		return record{}, platform.ErrNotFound
	}
	if err != nil {
		return record{}, err
	}
	found.paths = map[string]*string{"ktp": ktp, "kk": kk, "sim": sim, "selfie": selfie, "residence": residence, "job": job}
	found.Documents = Documents{KTP: ktp != nil, KK: kk != nil, SIM: sim != nil, Selfie: selfie != nil, Residence: residence != nil, Job: job != nil}
	found.ResidenceRequired = found.KTPAddress != nil && found.DomicileAddress != nil && !strings.EqualFold(*found.KTPAddress, *found.DomicileAddress)

	rows, err := s.db.Query(ctx, `SELECT status, note, created_at FROM membership_events WHERE membership_id = $1 ORDER BY id`, found.id)
	if err != nil {
		return record{}, err
	}
	defer rows.Close()
	found.Events = []Event{}
	for rows.Next() {
		var event Event
		if err := rows.Scan(&event.Status, &event.Note, &event.CreatedAt); err != nil {
			return record{}, err
		}
		found.Events = append(found.Events, event)
	}
	return found, rows.Err()
}

func (s *Service) move(ctx context.Context, id, actorID int64, from []string, to string, note *string) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var reason *string
	if to == "rejected" || to == "revoked" {
		reason = note
	}
	tag, err := tx.Exec(ctx,
		`UPDATE memberships SET status = $2::text, reason = $3, updated_at = now(),
		        submitted_at = CASE WHEN $2::text = 'submitted' THEN now() ELSE submitted_at END,
		        decided_at = CASE WHEN $2::text IN ('active', 'rejected', 'revoked') THEN now() WHEN $2::text = 'submitted' THEN NULL ELSE decided_at END
		 WHERE id = $1 AND status = ANY($4)`, id, to, reason, from)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errInvalidState
	}
	if _, err := tx.Exec(ctx, `INSERT INTO membership_events (membership_id, status, note, actor_id) VALUES ($1, $2, $3, $4)`, id, to, note, actorID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Service) download(ctx context.Context, found record, kind string) ([]byte, string, error) {
	path := found.paths[kind]
	if path == nil {
		return nil, "", errNoDocument
	}
	if s.storage == nil {
		return nil, "", errStorageUnavailable
	}
	data, contentType, err := s.storage.Download(ctx, *path)
	if err != nil {
		log.Printf("download %s of membership %s: %v", kind, found.publicID, err)
		return nil, "", errStorageFailed
	}
	return data, contentType, nil
}

func (s *Service) remove(ctx context.Context, objectPath string) {
	detached, cancel := context.WithTimeout(context.WithoutCancel(ctx), storageTimeout)
	defer cancel()
	if err := s.storage.Delete(detached, objectPath); err != nil {
		log.Printf("delete stored object %s: %v", objectPath, err)
	}
}

func editable(status string) bool {
	return status == "draft" || status == "rejected" || status == "revoked"
}
