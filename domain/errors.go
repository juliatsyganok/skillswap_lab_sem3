package domain

import "errors"

var (
	ErrStorageUnavailable = errors.New("storage unavailable")
	ErrNotFound           = errors.New("not found")
	ErrInvalidTransition  = errors.New("invalid state transition")
)

var (
	ErrForbidden  = errors.New("operation forbidden")
	ErrStaleOffer = errors.New("offer changed or no longer active")
	ErrDuplicate  = errors.New("conflicting identifier or duplicate response")
)
