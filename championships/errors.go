package championships

import "errors"

// ErrorKind classifies domain and validation errors returned by the championships package.
type ErrorKind string

const (
	KindInvalidRules             ErrorKind = "invalid_rules"
	KindInvalidInput             ErrorKind = "invalid_input"
	KindGroupDraw                ErrorKind = "group_draw"
	KindBracket                  ErrorKind = "bracket"
	KindGameFinish               ErrorKind = "game_finish"
	KindGameReopen               ErrorKind = "game_reopen"
	KindTieResolution            ErrorKind = "tie_resolution"
	KindDuplicateKnockoutPairing ErrorKind = "duplicate_knockout_pairing"
	KindTeamTwiceInRound         ErrorKind = "team_twice_in_round"
	KindDuplicateSlotKey         ErrorKind = "duplicate_slot_key"
	KindSelfPairing              ErrorKind = "self_pairing"
	KindRandomSource             ErrorKind = "random_source"
	KindInvalidEnum              ErrorKind = "invalid_enum"
	KindLimitExceeded            ErrorKind = "limit_exceeded"
	KindDomainRule               ErrorKind = "domain_rule"
)

var (
	ErrInvalidRules             = errors.New("championships: invalid rules")
	ErrInvalidInput             = errors.New("championships: invalid input")
	ErrGroupDraw                = errors.New("championships: group draw error")
	ErrBracket                  = errors.New("championships: bracket error")
	ErrGameFinish               = errors.New("championships: game finish error")
	ErrGameReopen               = errors.New("championships: game reopen error")
	ErrTieResolution            = errors.New("championships: tie resolution error")
	ErrDuplicateKnockoutPairing = errors.New("championships: duplicate knockout pairing")
	ErrTeamTwiceInRound         = errors.New("championships: team twice in round")
	ErrDuplicateSlotKey         = errors.New("championships: duplicate slot key")
	ErrSelfPairing              = errors.New("championships: self pairing")
	ErrRandomSource             = errors.New("championships: random source error")
	ErrInvalidEnum              = errors.New("championships: invalid enum value")
	ErrLimitExceeded            = errors.New("championships: limit exceeded")
	ErrDomainRule               = errors.New("championships: domain rule violation")
)

var kindSentinels = map[ErrorKind]error{
	KindInvalidRules:             ErrInvalidRules,
	KindInvalidInput:             ErrInvalidInput,
	KindGroupDraw:                ErrGroupDraw,
	KindBracket:                  ErrBracket,
	KindGameFinish:               ErrGameFinish,
	KindGameReopen:               ErrGameReopen,
	KindTieResolution:            ErrTieResolution,
	KindDuplicateKnockoutPairing: ErrDuplicateKnockoutPairing,
	KindTeamTwiceInRound:         ErrTeamTwiceInRound,
	KindDuplicateSlotKey:         ErrDuplicateSlotKey,
	KindSelfPairing:              ErrSelfPairing,
	KindRandomSource:             ErrRandomSource,
	KindInvalidEnum:              ErrInvalidEnum,
	KindLimitExceeded:            ErrLimitExceeded,
	KindDomainRule:               ErrDomainRule,
}

// Error is a typed championship domain error carrying a Portuguese user-facing message.
type Error struct {
	Kind    ErrorKind
	Message string
}

// NewError constructs a typed championship domain error.
func NewError(kind ErrorKind, message string) *Error {
	return &Error{Kind: kind, Message: message}
}

func newError(kind ErrorKind, message string) *Error {
	return NewError(kind, message)
}

func (e *Error) Error() string {
	return e.Message
}

func (e *Error) Is(target error) bool {
	if e == nil || target == nil {
		return false
	}
	if sentinel, ok := kindSentinels[e.Kind]; ok && target == sentinel {
		return true
	}
	var other *Error
	if errors.As(target, &other) {
		if e.Kind != other.Kind {
			return false
		}
		return other.Message == "" || other.Message == e.Message
	}
	return false
}
