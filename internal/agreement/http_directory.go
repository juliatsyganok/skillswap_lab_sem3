package agreement

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"

	"skillswap/domain"
)

type HTTPDirectory struct {
	Client  *http.Client
	BaseURL string
	MaxBody int64
}

type offerDTO struct {
	ID     string `json:"id"`
	Active *bool  `json:"active"`
}

var _ OfferDirectory = (*HTTPDirectory)(nil)

func (d *HTTPDirectory) OfferInfo(ctx context.Context, offerID string) (OfferInfo, error) {
	if err := ctx.Err(); err != nil {
		return OfferInfo{}, err
	}

	if d.Client == nil || d.MaxBody <= 0 || d.MaxBody >= 1<<62 {
		return OfferInfo{}, fmt.Errorf("invalid directory configuration: %w", ErrDirectoryFailed)
	}

	address := strings.TrimRight(d.BaseURL, "/") +
		"/v1/offers/" + url.PathEscape(offerID)

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		address,
		nil,
	)
	if err != nil {
		return OfferInfo{}, directoryError(ctx, err)
	}

	req.Header.Set("Accept", "application/json")

	resp, err := d.Client.Do(req)
	if err != nil {
		return OfferInfo{}, directoryError(ctx, err)
	}
	defer resp.Body.Close()

	if err := ctx.Err(); err != nil {
		return OfferInfo{}, err
	}

	switch resp.StatusCode {
	case http.StatusNotFound:
		return OfferInfo{}, fmt.Errorf("offer %s: %w", offerID, domain.ErrNotFound)

	case http.StatusOK:

	default:
		return OfferInfo{}, fmt.Errorf("directory status %d: %w", resp.StatusCode, ErrDirectoryFailed)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, d.MaxBody+1))
	if err != nil {
		return OfferInfo{}, directoryError(ctx, err)
	}

	if int64(len(body)) > d.MaxBody {
		return OfferInfo{}, fmt.Errorf("directory response too large: %w", ErrDirectoryFailed)
	}

	var dto offerDTO

	if err := json.Unmarshal(body, &dto); err != nil {
		return OfferInfo{}, directoryError(ctx, err)
	}

	if dto.ID == "" || dto.ID != offerID || dto.Active == nil {
		return OfferInfo{}, fmt.Errorf("invalid directory response: %w", ErrDirectoryFailed)
	}

	if err := ctx.Err(); err != nil {
		return OfferInfo{}, err
	}

	return OfferInfo{
		ID:     dto.ID,
		Active: *dto.Active,
	}, nil
}

func directoryError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return fmt.Errorf("directory request: %w", ctx.Err())
	}

	if errors.Is(err, context.Canceled) {
		return fmt.Errorf("directory request: %w", context.Canceled)
	}

	var netErr net.Error

	if errors.Is(err, context.DeadlineExceeded) ||
		(errors.As(err, &netErr) && netErr.Timeout()) {
		return fmt.Errorf("directory timeout: %w", context.DeadlineExceeded)
	}

	return fmt.Errorf("%w: %v", ErrDirectoryFailed, err)
}
