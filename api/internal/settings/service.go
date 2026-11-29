package settings

import (
	"context"
	"errors"

	"github.com/gin-gonic/gin"

	"go-rent/api/internal/platform"
)

type UpdateInput struct {
	Values map[string]any `json:"values" binding:"required,min=1"`
}

type Service struct {
	repo *Repository
}

func NewService(repo *Repository) *Service {
	return &Service{repo: repo}
}

func (s *Service) List(ctx context.Context) ([]Setting, error) {
	values, err := s.repo.Effective(ctx)
	if err != nil {
		return nil, err
	}
	return Describe(values), nil
}

func (s *Service) Update(ctx context.Context, actorID int64, input UpdateInput) ([]Setting, error) {
	changes, problems := Normalize(input.Values)
	if len(problems) > 0 {
		details := gin.H{}
		for key, problem := range problems {
			details[key] = problem
		}
		return nil, platform.InvalidRequest(details)
	}

	values, err := s.repo.Update(ctx, actorID, changes)
	var invalid *ValidationError
	if errors.As(err, &invalid) {
		return nil, platform.InvalidRequest(invalid.Details)
	}
	if err != nil {
		return nil, err
	}
	return Describe(values), nil
}

func (s *Service) Values(ctx context.Context) (Values, error) {
	return s.repo.Effective(ctx)
}

type Banner struct {
	Title     string `json:"title"`
	Text      string `json:"text"`
	Link      string `json:"link"`
	LinkLabel string `json:"link_label"`
}

func (s *Service) Banner(ctx context.Context) (*Banner, error) {
	values, err := s.repo.Effective(ctx)
	if err != nil {
		return nil, err
	}
	if values.Text(KeyBannerTitle) == "" {
		return nil, nil
	}
	return &Banner{
		Title: values.Text(KeyBannerTitle), Text: values.Text(KeyBannerText),
		Link: values.Text(KeyBannerLink), LinkLabel: values.Text(KeyBannerLinkLabel),
	}, nil
}
