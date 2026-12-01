package theme

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"go-rent/api/internal/platform"
)

var tokenNames = []string{"bg", "surface", "text", "muted", "line", "rule", "panel", "panel-line", "brand", "on-brand", "brand-text", "cta", "on-cta", "cta-border", "ink", "on-ink"}

var hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

type pair struct {
	label        string
	front, back  string
	minimumRatio float64
}

var readablePairs = []pair{
	{"the text on the background", "text", "bg", 4.5},
	{"the text on a card", "text", "surface", 4.5},
	{"the secondary text on the background", "muted", "bg", 4.5},
	{"the text on the brand color", "on-brand", "brand", 4.5},
	{"the brand color as text on a card", "brand-text", "surface", 4.5},
	{"the brand color against the page", "brand", "bg", 3},
	{"the brand color against a card", "brand", "surface", 3},
	{"the text on the action color", "on-cta", "cta", 4.5},
	{"the text on the dark band", "on-ink", "ink", 4.5},
	{"the edge of the action button on a card", "cta-border", "surface", 3},
	{"the border of a field on a card", "line", "surface", 3},
}

type Base struct {
	Text       string `json:"text"`
	Background string `json:"background"`
	Primary    string `json:"primary"`
	Secondary  string `json:"secondary"`
	Accent     string `json:"accent"`
}

type Tokens struct {
	Light map[string]string `json:"light"`
	Dark  map[string]string `json:"dark"`
}

type Theme struct {
	Base      Base      `json:"base"`
	BaseDark  *Base     `json:"base_dark"`
	Tokens    Tokens    `json:"tokens"`
	UpdatedAt time.Time `json:"updated_at"`
}

type Input struct {
	Base     Base   `json:"base"`
	BaseDark *Base  `json:"base_dark"`
	Tokens   Tokens `json:"tokens"`
}

type Service struct {
	db *pgxpool.Pool
}

func NewService(db *pgxpool.Pool) *Service {
	return &Service{db: db}
}

func (s *Service) Get(ctx context.Context) (*Theme, error) {
	var theme Theme
	var base, baseDark, tokens []byte
	err := s.db.QueryRow(ctx, `SELECT base, base_dark, tokens, updated_at FROM site_theme WHERE id`).Scan(&base, &baseDark, &tokens, &theme.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(base, &theme.Base); err != nil {
		return nil, err
	}
	if baseDark != nil {
		theme.BaseDark = &Base{}
		if err := json.Unmarshal(baseDark, theme.BaseDark); err != nil {
			return nil, err
		}
	}
	if err := json.Unmarshal(tokens, &theme.Tokens); err != nil {
		return nil, err
	}
	return &theme, nil
}

func (s *Service) Save(ctx context.Context, userID int64, input Input) (*Theme, error) {
	if err := validate(input); err != nil {
		return nil, err
	}
	base, _ := json.Marshal(input.Base)
	var baseDark []byte
	if input.BaseDark != nil {
		baseDark, _ = json.Marshal(input.BaseDark)
	}
	tokens, _ := json.Marshal(input.Tokens)
	if _, err := s.db.Exec(ctx,
		`INSERT INTO site_theme (id, base, base_dark, tokens, updated_by, updated_at) VALUES (true, $1, $2, $3, $4, now())
		 ON CONFLICT (id) DO UPDATE SET base = EXCLUDED.base, base_dark = EXCLUDED.base_dark, tokens = EXCLUDED.tokens, updated_by = EXCLUDED.updated_by, updated_at = now()`,
		base, baseDark, tokens, userID); err != nil {
		return nil, err
	}
	if err := s.audit(ctx, userID, "saved", base); err != nil {
		return nil, err
	}
	return s.Get(ctx)
}

func (s *Service) Reset(ctx context.Context, userID int64) error {
	if _, err := s.db.Exec(ctx, `DELETE FROM site_theme`); err != nil {
		return err
	}
	return s.audit(ctx, userID, "reset", nil)
}

func validate(input Input) error {
	problems := gin.H{}
	bases := map[string]*Base{"base": &input.Base, "base_dark": input.BaseDark}
	for key, base := range bases {
		if base == nil {
			continue
		}
		for name, color := range map[string]string{"text": base.Text, "background": base.Background, "primary": base.Primary, "secondary": base.Secondary, "accent": base.Accent} {
			if !hexColor.MatchString(color) {
				problems[key+"."+name] = "must be a color like #1B2737"
			}
		}
	}
	for mode, tokens := range map[string]map[string]string{"light": input.Tokens.Light, "dark": input.Tokens.Dark} {
		for _, name := range tokenNames {
			if !hexColor.MatchString(tokens[name]) {
				problems["tokens."+mode+"."+name] = "must be a color like #1B2737"
			}
		}
		for name := range tokens {
			if !containsName(name) {
				problems["tokens."+mode+"."+name] = "is not a known token"
			}
		}
	}
	if len(problems) > 0 {
		return platform.InvalidRequest(problems)
	}
	var weak []string
	for mode, tokens := range map[string]map[string]string{"light": input.Tokens.Light, "dark": input.Tokens.Dark} {
		for _, p := range readablePairs {
			if ratio := contrast(tokens[p.front], tokens[p.back]); ratio < p.minimumRatio {
				weak = append(weak, fmt.Sprintf("%s (%s theme) is %.1f:1, below %.1f:1", p.label, mode, ratio, p.minimumRatio))
			}
		}
	}
	if len(weak) > 0 {
		sort.Strings(weak)
		return platform.InvalidRequest(gin.H{"contrast": strings.Join(weak, "; ")})
	}
	return nil
}

func containsName(name string) bool {
	for _, known := range tokenNames {
		if known == name {
			return true
		}
	}
	return false
}

func luminance(color string) float64 {
	channel := func(offset int) float64 {
		value, _ := strconv.ParseUint(color[offset:offset+2], 16, 8)
		v := float64(value) / 255
		if v <= 0.04045 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	return 0.2126*channel(1) + 0.7152*channel(3) + 0.0722*channel(5)
}

func contrast(a, b string) float64 {
	x, y := luminance(a), luminance(b)
	if x < y {
		x, y = y, x
	}
	return (x + 0.05) / (y + 0.05)
}

type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

func (h *Handler) RegisterRoutes(public *gin.RouterGroup, authed *gin.RouterGroup, writeLimit gin.HandlerFunc) {
	public.GET("/theme", h.public)
	authed.GET("/admin/theme", platform.Require("appearance.manage"), h.get)
	authed.PUT("/admin/theme", platform.Require("appearance.manage"), writeLimit, h.save)
	authed.DELETE("/admin/theme", platform.Require("appearance.manage"), writeLimit, h.reset)
}

func (h *Handler) public(c *gin.Context) {
	theme, err := h.service.Get(c.Request.Context())
	if err != nil {
		platform.Fail(c, err)
		return
	}
	if theme == nil {
		platform.OK(c, http.StatusOK, gin.H{"tokens": nil})
		return
	}
	platform.OK(c, http.StatusOK, gin.H{"tokens": theme.Tokens})
}

func (h *Handler) get(c *gin.Context) {
	theme, err := h.service.Get(c.Request.Context())
	if err != nil {
		platform.Fail(c, err)
		return
	}
	platform.OK(c, http.StatusOK, theme)
}

func (h *Handler) save(c *gin.Context) {
	var input Input
	if err := c.ShouldBindJSON(&input); err != nil {
		platform.Fail(c, platform.BindError(err))
		return
	}
	theme, err := h.service.Save(c.Request.Context(), platform.CurrentUser(c).ID, input)
	if err != nil {
		platform.Fail(c, err)
		return
	}
	platform.OK(c, http.StatusOK, theme)
}

func (h *Handler) reset(c *gin.Context) {
	if err := h.service.Reset(c.Request.Context(), platform.CurrentUser(c).ID); err != nil {
		platform.Fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (s *Service) audit(ctx context.Context, userID int64, action string, base []byte) error {
	detail, _ := json.Marshal(map[string]any{"action": action, "base": json.RawMessage(base)})
	if base == nil {
		detail, _ = json.Marshal(map[string]any{"action": action})
	}
	_, err := s.db.Exec(ctx, `INSERT INTO access_audit (kind, target, detail, changed_by) VALUES ('theme', 'site', $1, $2)`, detail, userID)
	return err
}
