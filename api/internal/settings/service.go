package settings

import (
	"context"
	"errors"

	"github.com/gin-gonic/gin"

	"go-rent/api/internal/platform"
)

type UpdateInput struct {
	Values map[string]int `json:"values" binding:"required,min=1"`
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
	return listOf(values), nil
}

func (s *Service) Update(ctx context.Context, actorID int64, input UpdateInput) ([]Setting, error) {
	problems := gin.H{}
	for key, value := range input.Values {
		definition, known := definitionOf(key)
		switch {
		case !known:
			problems[key] = "unknown setting"
		case checkRange(definition, value) != "":
			problems[key] = checkRange(definition, value)
		}
	}
	if len(problems) > 0 {
		return nil, platform.InvalidRequest(problems)
	}

	values, err := s.repo.Update(ctx, actorID, input.Values)
	var invalid *ValidationError
	if errors.As(err, &invalid) {
		return nil, platform.InvalidRequest(invalid.Details)
	}
	if err != nil {
		return nil, err
	}
	return listOf(values), nil
}

func (s *Service) Values(ctx context.Context) (map[string]int, error) {
	return s.repo.Effective(ctx)
}

func listOf(values map[string]int) []Setting {
	list := make([]Setting, 0, len(definitions))
	for _, definition := range definitions {
		list = append(list, Setting{Definition: definition, Value: values[definition.Key]})
	}
	return list
}
