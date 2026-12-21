package matching

import (
	"context"
	"fmt"
	"skillswap/domain"
)

type Service struct {
	reader     ProfileReader
	agreements AgreementReader
}

func NewService(reader ProfileReader, agreements AgreementReader) *Service {
	return &Service{reader: reader, agreements: agreements}
}

// FindMatchFor возвращает доступные пары: взаимно совместимых кандидатов
// без тех, с кем договорённость уже подтверждена.
func (s *Service) FindMatchFor(userID string) ([]string, error) {
	return s.FindMatchForContext(context.Background(), userID)
}
func (s *Service) FindMatchForContext(ctx context.Context, userID string) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var subject domain.User
	var err error
	if r, ok := s.reader.(interface {
		GetContext(context.Context, string) (domain.User, error)
	}); ok {
		subject, err = r.GetContext(ctx, userID)
	} else {
		subject, err = s.reader.Get(userID)
	}
	if err != nil {
		return nil, fmt.Errorf("get subject: %w", err)
	}
	var candidates []domain.User
	if r, ok := s.reader.(interface {
		ListContext(context.Context) ([]domain.User, error)
	}); ok {
		candidates, err = r.ListContext(ctx)
	} else {
		candidates, err = s.reader.List()
	}
	if err != nil {
		return nil, fmt.Errorf("list: %w", err)
	}
	var offers []domain.Offer
	if r, ok := s.agreements.(interface {
		GetOffersContext(context.Context) ([]domain.Offer, error)
	}); ok {
		offers, err = r.GetOffersContext(ctx)
	} else {
		offers, err = s.agreements.GetOffers()
	}
	if err != nil {
		return nil, fmt.Errorf("get offers: %w", err)
	}
	var responses []domain.Response
	if r, ok := s.agreements.(interface {
		ListResponsesContext(context.Context) ([]domain.Response, error)
	}); ok {
		responses, err = r.ListResponsesContext(ctx)
	} else {
		responses, err = s.agreements.ListResponses()
	}
	if err != nil {
		return nil, fmt.Errorf("list responses: %w", err)
	}
	partners := ConfirmedPartners(subject.ID, offers, responses)
	return ExcludePartners(FindMatch(subject, candidates), partners), ctx.Err()
}
