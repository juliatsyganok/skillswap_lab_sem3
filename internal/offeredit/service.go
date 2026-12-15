package offeredit

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"unicode/utf8"
)

var (
	ErrInvalidRequest    = errors.New("invalid offer edit")
	ErrNotFound          = errors.New("offer not found")
	ErrForbidden         = errors.New("offer edit forbidden")
	ErrVersionConflict   = errors.New("offer version conflict")
	ErrRetryable         = errors.New("offer transaction retryable")
	ErrCommitUnconfirmed = errors.New("offer commit unconfirmed")
)

var idFormat = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

type Offer struct {
	ID          string `json:"id"`
	AuthorID    string `json:"author_id"`
	SkillName   string `json:"skill_name"`
	SkillLevel  string `json:"skill_level"`
	Format      string `json:"format"`
	Status      string `json:"status"`
	Description string `json:"description"`
	Version     int64  `json:"version"`
}

type Command struct {
	ID              string  `json:"-"`
	ActorID         string  `json:"-"`
	ExpectedVersion int64   `json:"expected_version"`
	Description     *string `json:"description"`
}

type Repository interface {
	Get(context.Context, string, string) (Offer, error)
	Update(context.Context, Command) (Offer, error)
}

type Service struct{ repo Repository }

func NewService(repo Repository) *Service { return &Service{repo: repo} }

func (s *Service) Get(ctx context.Context, id, actor string) (Offer, error) {
	if !idFormat.MatchString(id) || !idFormat.MatchString(actor) {
		return Offer{}, ErrInvalidRequest
	}
	return s.repo.Get(ctx, id, actor)
}

func (s *Service) Update(ctx context.Context, cmd Command) (Offer, error) {
	if !cmd.Valid() {
		return Offer{}, ErrInvalidRequest
	}
	return s.repo.Update(ctx, cmd)
}

func (cmd Command) Valid() bool {
	return idFormat.MatchString(cmd.ID) && idFormat.MatchString(cmd.ActorID) && cmd.ExpectedVersion > 0 &&
		cmd.Description != nil && utf8.ValidString(*cmd.Description) && !strings.ContainsRune(*cmd.Description, 0) && utf8.RuneCountInString(*cmd.Description) <= 2000
}
