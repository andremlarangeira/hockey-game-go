package tenancy

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"math/big"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/crypt"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
)

// PublicTokenLength is the exact length of generated public share tokens.
const PublicTokenLength = 40

const publicTokenAlphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

// ErrPublicLinkNotFound is returned uniformly for invalid, missing, disabled,
// revoked, or wrong-resource public tokens.
var ErrPublicLinkNotFound = errors.New("tenancy: public link not found")

// PublicMatchData holds a publicly resolved match and its tenant-scoped goals.
type PublicMatchData struct {
	Match models.HockeyMatch
	Goals []models.Goal
}

// PublicPlayerData holds a publicly resolved player, card stats, and team colors.
type PublicPlayerData struct {
	Player         models.Player
	Aggregates     PlayerCardAggregates
	PrimaryColor   string
	SecondaryColor string
	OwnerExists    bool
}

// PublicChampionshipData holds a publicly resolved championship and its tenant-scoped data.
type PublicChampionshipData struct {
	Championship   models.Championship
	Teams          []models.ChampionshipTeam
	Players        []models.ChampionshipPlayer
	Games          []models.ChampionshipGame
	Events         []models.ChampionshipGameEvent
	PrimaryColor   string
	SecondaryColor string
	OwnerExists    bool
}

// PublicChampionshipGameData holds a publicly resolved championship game, its participating teams,
// active events, and players referenced by those events.
type PublicChampionshipGameData struct {
	Championship models.Championship
	Game         models.ChampionshipGame
	Teams        []models.ChampionshipTeam
	Events       []models.ChampionshipGameEvent
	Players      []models.ChampionshipPlayer
}

type publicLinkState struct {
	ID              int64
	UserID          int64
	PublicTokenHash *string
	PublicTokenEnc  *crypt.Encrypted[string]
	PublicEnabledAt *time.Time
}

func isValidPublicToken(token string) bool {
	if len(token) != PublicTokenLength {
		return false
	}
	for i := range len(token) {
		c := token[i]
		isDigit := c >= '0' && c <= '9'
		isUpper := c >= 'A' && c <= 'Z'
		isLower := c >= 'a' && c <= 'z'
		if !isDigit && !isUpper && !isLower {
			return false
		}
	}
	return true
}

// HashPublicToken returns the 64-character lowercase hex SHA-256 digest of token.
func HashPublicToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// EncryptPublicToken encrypts token using the application's configured encrypter
// in the exact format persisted by crypt.Encrypted[string].
func EncryptPublicToken(ctx context.Context, token string) (string, error) {
	encrypter, err := crypt.From(ctx)
	if err != nil {
		return "", err
	}
	return crypt.NewEncrypted(token).Encrypt(encrypter)
}

func generatePublicToken() (string, error) {
	maxIdx := big.NewInt(int64(len(publicTokenAlphabet)))
	buf := make([]byte, PublicTokenLength)
	for i := range PublicTokenLength {
		n, err := rand.Int(rand.Reader, maxIdx)
		if err != nil {
			return "", err
		}
		buf[i] = publicTokenAlphabet[n.Int64()]
	}
	return string(buf), nil
}

func tokenMatchesHash(token string, storedHash *string) bool {
	if storedHash == nil || !isValidPublicToken(token) {
		return false
	}
	return *storedHash == HashPublicToken(token)
}

var allowedPublicLinkColumns = map[string]bool{
	"public_token_hash": true,
	"public_token_enc":  true,
	"public_enabled_at": true,
}

func updatePublicLinkColumns[T any](ctx context.Context, id int64, values db.Values) (int64, error) {
	user := currentUser(ctx)
	if user == nil {
		return 0, auth.ErrUnauthenticated
	}
	for col := range values {
		if !allowedPublicLinkColumns[col] {
			return 0, ErrColumnNotAllowed
		}
	}
	return model.Query[T]().
		WhereEq("id", id).
		WhereEq("user_id", user.ID).
		Update(ctx, values)
}

func enableResourcePublicLink[T any](
	ctx context.Context,
	id int64,
	extract func(T) publicLinkState,
) (string, error) {
	user := currentUser(ctx)
	if user == nil {
		return "", auth.ErrUnauthenticated
	}

	var resultToken string
	err := db.Transaction(ctx, func(txCtx context.Context) error {
		record, err := model.Query[T]().
			WhereEq("id", id).
			WhereEq("user_id", user.ID).
			First(txCtx)
		if err != nil {
			return err
		}
		state := extract(record)
		now := date.Now(txCtx).UTC()

		if state.PublicEnabledAt != nil && state.PublicTokenEnc != nil && tokenMatchesHash(state.PublicTokenEnc.Value, state.PublicTokenHash) {
			resultToken = state.PublicTokenEnc.Value
			return nil
		}

		for range 5 {
			tok, err := generatePublicToken()
			if err != nil {
				return err
			}
			if state.PublicTokenEnc != nil && tok == state.PublicTokenEnc.Value {
				continue
			}
			_, updErr := updatePublicLinkColumns[T](txCtx, id, db.Values{
				"public_token_hash": HashPublicToken(tok),
				"public_token_enc":  tok,
				"public_enabled_at": now,
			})
			if updErr == nil {
				resultToken = tok
				return nil
			}
			if db.FailureOf(updErr) != db.UniqueViolation {
				return updErr
			}
		}

		return errors.New("tenancy: failed to allocate unique public token")
	})
	if err != nil {
		return "", err
	}
	return resultToken, nil
}

func regenerateResourcePublicLink[T any](
	ctx context.Context,
	id int64,
	extract func(T) publicLinkState,
) (string, error) {
	user := currentUser(ctx)
	if user == nil {
		return "", auth.ErrUnauthenticated
	}

	var resultToken string
	err := db.Transaction(ctx, func(txCtx context.Context) error {
		record, err := model.Query[T]().
			WhereEq("id", id).
			WhereEq("user_id", user.ID).
			First(txCtx)
		if err != nil {
			return err
		}
		state := extract(record)
		oldToken := ""
		if state.PublicTokenEnc != nil {
			oldToken = state.PublicTokenEnc.Value
		}
		now := date.Now(txCtx).UTC()

		for range 5 {
			tok, err := generatePublicToken()
			if err != nil {
				return err
			}
			if oldToken != "" && tok == oldToken {
				continue
			}
			_, updErr := updatePublicLinkColumns[T](txCtx, id, db.Values{
				"public_token_hash": HashPublicToken(tok),
				"public_token_enc":  tok,
				"public_enabled_at": now,
			})
			if updErr == nil {
				resultToken = tok
				return nil
			}
			if db.FailureOf(updErr) != db.UniqueViolation {
				return updErr
			}
		}

		return errors.New("tenancy: failed to regenerate unique public token")
	})
	if err != nil {
		return "", err
	}
	return resultToken, nil
}

func disableResourcePublicLink[T any](ctx context.Context, id int64) error {
	user := currentUser(ctx)
	if user == nil {
		return auth.ErrUnauthenticated
	}

	return db.Transaction(ctx, func(txCtx context.Context) error {
		type idOnly struct {
			ID int64
		}
		if _, err := model.Query[T]().
			WhereEq("id", id).
			WhereEq("user_id", user.ID).
			Select("id").
			First[idOnly](txCtx); err != nil {
			return err
		}

		_, err := updatePublicLinkColumns[T](txCtx, id, db.Values{
			"public_token_hash": nil,
			"public_token_enc":  nil,
			"public_enabled_at": nil,
		})
		return err
	})
}

func extractMatchPublicLink(m models.HockeyMatch) publicLinkState {
	return publicLinkState{
		ID:              m.ID,
		UserID:          m.UserID,
		PublicTokenHash: m.PublicTokenHash,
		PublicTokenEnc:  m.PublicTokenEnc,
		PublicEnabledAt: m.PublicEnabledAt,
	}
}

func extractPlayerPublicLink(p models.Player) publicLinkState {
	return publicLinkState{
		ID:              p.ID,
		UserID:          p.UserID,
		PublicTokenHash: p.PublicTokenHash,
		PublicTokenEnc:  p.PublicTokenEnc,
		PublicEnabledAt: p.PublicEnabledAt,
	}
}

func extractChampionshipPublicLink(c models.Championship) publicLinkState {
	return publicLinkState{
		ID:              c.ID,
		UserID:          c.UserID,
		PublicTokenHash: c.PublicTokenHash,
		PublicTokenEnc:  c.PublicTokenEnc,
		PublicEnabledAt: c.PublicEnabledAt,
	}
}

// EnableMatchPublicLink activates a new public token for the tenant's match,
// or reuses the current token when the link is already active.
func EnableMatchPublicLink(ctx context.Context, matchID int64) (string, error) {
	return enableResourcePublicLink(ctx, matchID, extractMatchPublicLink)
}

// RegenerateMatchPublicLink replaces the match's public token with a new 40-char token.
func RegenerateMatchPublicLink(ctx context.Context, matchID int64) (string, error) {
	return regenerateResourcePublicLink(ctx, matchID, extractMatchPublicLink)
}

// DisableMatchPublicLink clears the match's public token hash, ciphertext, and enabled timestamp.
func DisableMatchPublicLink(ctx context.Context, matchID int64) error {
	return disableResourcePublicLink[models.HockeyMatch](ctx, matchID)
}

// EnablePlayerPublicLink activates a new public token for the tenant's player,
// or reuses the current token when the link is already active.
func EnablePlayerPublicLink(ctx context.Context, playerID int64) (string, error) {
	return enableResourcePublicLink(ctx, playerID, extractPlayerPublicLink)
}

// RegeneratePlayerPublicLink replaces the player's public token with a new 40-char token.
func RegeneratePlayerPublicLink(ctx context.Context, playerID int64) (string, error) {
	return regenerateResourcePublicLink(ctx, playerID, extractPlayerPublicLink)
}

// DisablePlayerPublicLink clears the player's public token hash, ciphertext, and enabled timestamp.
func DisablePlayerPublicLink(ctx context.Context, playerID int64) error {
	return disableResourcePublicLink[models.Player](ctx, playerID)
}

// EnableChampionshipPublicLink activates a new public token for the tenant's championship,
// or reuses the current token when the link is already active.
func EnableChampionshipPublicLink(ctx context.Context, championshipID int64) (string, error) {
	return enableResourcePublicLink(ctx, championshipID, extractChampionshipPublicLink)
}

// RegenerateChampionshipPublicLink replaces the championship's public token with a new 40-char token.
func RegenerateChampionshipPublicLink(ctx context.Context, championshipID int64) (string, error) {
	return regenerateResourcePublicLink(ctx, championshipID, extractChampionshipPublicLink)
}

// DisableChampionshipPublicLink clears the championship's public token hash, ciphertext, and enabled timestamp.
func DisableChampionshipPublicLink(ctx context.Context, championshipID int64) error {
	return disableResourcePublicLink[models.Championship](ctx, championshipID)
}

type publicLookupRow struct {
	ID     int64
	UserID int64
}

func lookupPublicResourceID(ctx context.Context, table, token string) (publicLookupRow, error) {
	if !isValidPublicToken(token) {
		return publicLookupRow{}, ErrPublicLinkNotFound
	}
	expectedHash := HashPublicToken(token)

	// SQL filter on (public_token_hash, public_enabled_at IS NOT NULL) is the single gate;
	// public_token_enc is never decrypted on public requests (owner-only display).
	row, err := db.Table(table).
		Select("id", "user_id").
		WhereEq("public_token_hash", expectedHash).
		WhereNotNull("public_enabled_at").
		First[publicLookupRow](ctx)
	if err != nil {
		if db.IsNotFound(err) {
			return publicLookupRow{}, ErrPublicLinkNotFound
		}
		return publicLookupRow{}, err
	}

	return row, nil
}

// ResolvePublicMatch validates token format/size, resolves the active match through the single
// SQL gate (public_token_hash = ? AND public_enabled_at IS NOT NULL), and reads the match and
// its goals strictly under auth.WithUser for the owning tenant without decrypting public_token_enc.
func ResolvePublicMatch(ctx context.Context, token string) (PublicMatchData, error) {
	row, err := lookupPublicResourceID(ctx, "matches", token)
	if err != nil {
		return PublicMatchData{}, err
	}

	tenantCtx := auth.WithUser(ctx, &models.User{ID: row.UserID})
	match, err := Query[models.HockeyMatch](tenantCtx, func(q *Filter[models.HockeyMatch]) *Filter[models.HockeyMatch] {
		return q.WhereEq("id", row.ID)
	}).Select(
		"id", "user_id", "home_score", "away_score", "roster", "timeline",
		"started_at", "finished_at", "created_at", "updated_at",
	).First(tenantCtx)
	if err != nil {
		if db.IsNotFound(err) {
			return PublicMatchData{}, ErrPublicLinkNotFound
		}
		return PublicMatchData{}, err
	}

	goals, err := Query[models.Goal](tenantCtx, func(q *Filter[models.Goal]) *Filter[models.Goal] {
		return q.WhereEq("match_id", match.ID)
	}).OrderBy("recorded_at").OrderBy("id").Get(tenantCtx)
	if err != nil {
		return PublicMatchData{}, err
	}

	return PublicMatchData{
		Match: match,
		Goals: goals,
	}, nil
}

// ResolvePublicPlayer validates token format/size, resolves the active player through the single
// SQL gate (public_token_hash = ? AND public_enabled_at IS NOT NULL), and reads the player's
// card aggregates and team colors strictly under auth.WithUser for the owning tenant without
// decrypting public_token_enc.
func ResolvePublicPlayer(ctx context.Context, token string) (PublicPlayerData, error) {
	row, err := lookupPublicResourceID(ctx, "players", token)
	if err != nil {
		return PublicPlayerData{}, err
	}

	tenantCtx := auth.WithUser(ctx, &models.User{ID: row.UserID})
	player, err := Query[models.Player](tenantCtx, func(q *Filter[models.Player]) *Filter[models.Player] {
		return q.WhereEq("id", row.ID)
	}).Select(
		"id", "user_id", "name", "jersey_number", "photo_path", "level",
		"archived_at", "created_at", "updated_at",
	).First(tenantCtx)
	if err != nil {
		if db.IsNotFound(err) {
			return PublicPlayerData{}, ErrPublicLinkNotFound
		}
		return PublicPlayerData{}, err
	}

	aggs, err := ReadPlayerCardAggregates(tenantCtx, player.ID, nil, nil)
	if err != nil {
		return PublicPlayerData{}, err
	}

	type userColorsRow struct {
		PrimaryColor   string
		SecondaryColor string
	}
	var primary, secondary string
	ownerExists := false
	colorsRow, err := db.Table("users").
		Select("primary_color", "secondary_color").
		WhereEq("id", row.UserID).
		First[userColorsRow](tenantCtx)
	if err == nil {
		ownerExists = true
		primary = colorsRow.PrimaryColor
		secondary = colorsRow.SecondaryColor
	} else if !db.IsNotFound(err) {
		return PublicPlayerData{}, err
	}

	return PublicPlayerData{
		Player:         player,
		Aggregates:     aggs,
		PrimaryColor:   primary,
		SecondaryColor: secondary,
		OwnerExists:    ownerExists,
	}, nil
}

// ResolvePublicChampionship validates token format/size, resolves the active championship through
// the single SQL gate (public_token_hash = ? AND public_enabled_at IS NOT NULL), and reads its
// teams, players, games, active events, and owner colors strictly under auth.WithUser without
// decrypting public_token_enc.
func ResolvePublicChampionship(ctx context.Context, token string) (PublicChampionshipData, error) {
	row, err := lookupPublicResourceID(ctx, "championships", token)
	if err != nil {
		return PublicChampionshipData{}, err
	}

	tenantCtx := auth.WithUser(ctx, &models.User{ID: row.UserID})
	champ, err := Query[models.Championship](tenantCtx, func(q *Filter[models.Championship]) *Filter[models.Championship] {
		return q.WhereEq("id", row.ID)
	}).Select(
		"id", "user_id", "name", "city", "venue", "starts_on", "ends_on",
		"status", "rules", "manual_tie_resolutions",
		"drawn_at", "bracket_generated_at", "completed_at",
		"created_at", "updated_at",
	).First(tenantCtx)
	if err != nil {
		if db.IsNotFound(err) {
			return PublicChampionshipData{}, ErrPublicLinkNotFound
		}
		return PublicChampionshipData{}, err
	}

	teams, err := Query[models.ChampionshipTeam](tenantCtx, func(q *Filter[models.ChampionshipTeam]) *Filter[models.ChampionshipTeam] {
		return q.WhereEq("championship_id", champ.ID)
	}).OrderBy("name").OrderBy("id").Get(tenantCtx)
	if err != nil {
		return PublicChampionshipData{}, err
	}

	players, err := Query[models.ChampionshipPlayer](tenantCtx, func(q *Filter[models.ChampionshipPlayer]) *Filter[models.ChampionshipPlayer] {
		return q.WhereEq("championship_id", champ.ID)
	}).OrderBy("name").OrderBy("id").Get(tenantCtx)
	if err != nil {
		return PublicChampionshipData{}, err
	}

	games, err := Query[models.ChampionshipGame](tenantCtx, func(q *Filter[models.ChampionshipGame]) *Filter[models.ChampionshipGame] {
		return q.WhereEq("championship_id", champ.ID)
	}).OrderBy("round_number").OrderBy("id").Get(tenantCtx)
	if err != nil {
		return PublicChampionshipData{}, err
	}

	events, err := Query[models.ChampionshipGameEvent](tenantCtx, func(q *Filter[models.ChampionshipGameEvent]) *Filter[models.ChampionshipGameEvent] {
		return q.WhereEq("championship_id", champ.ID)
	}).OrderBy("id").Get(tenantCtx)
	if err != nil {
		return PublicChampionshipData{}, err
	}

	type userColorsRow struct {
		PrimaryColor   string
		SecondaryColor string
	}
	var primary, secondary string
	ownerExists := false
	colorsRow, err := db.Table("users").
		Select("primary_color", "secondary_color").
		WhereEq("id", row.UserID).
		First[userColorsRow](tenantCtx)
	if err == nil {
		ownerExists = true
		primary = colorsRow.PrimaryColor
		secondary = colorsRow.SecondaryColor
	} else if !db.IsNotFound(err) {
		return PublicChampionshipData{}, err
	}

	return PublicChampionshipData{
		Championship:   champ,
		Teams:          teams,
		Players:        players,
		Games:          games,
		Events:         events,
		PrimaryColor:   primary,
		SecondaryColor: secondary,
		OwnerExists:    ownerExists,
	}, nil
}

// ResolvePublicChampionshipGame validates token format/size and gameID, resolves the active
// championship through the single SQL gate, verifies the game belongs to that championship
// and tenant, and loads its teams, active events, and referenced players without decrypting
// public_token_enc.
func ResolvePublicChampionshipGame(ctx context.Context, token string, gameID int64) (PublicChampionshipGameData, error) {
	if gameID <= 0 {
		return PublicChampionshipGameData{}, ErrPublicLinkNotFound
	}

	row, err := lookupPublicResourceID(ctx, "championships", token)
	if err != nil {
		return PublicChampionshipGameData{}, err
	}

	tenantCtx := auth.WithUser(ctx, &models.User{ID: row.UserID})
	champ, err := Query[models.Championship](tenantCtx, func(q *Filter[models.Championship]) *Filter[models.Championship] {
		return q.WhereEq("id", row.ID)
	}).Select(
		"id", "user_id", "name", "city", "venue", "starts_on", "ends_on",
		"status", "drawn_at", "bracket_generated_at", "completed_at",
		"created_at", "updated_at",
	).First(tenantCtx)
	if err != nil {
		if db.IsNotFound(err) {
			return PublicChampionshipGameData{}, ErrPublicLinkNotFound
		}
		return PublicChampionshipGameData{}, err
	}

	game, err := Query[models.ChampionshipGame](tenantCtx, func(q *Filter[models.ChampionshipGame]) *Filter[models.ChampionshipGame] {
		return q.WhereEq("championship_id", champ.ID).WhereEq("id", gameID)
	}).First(tenantCtx)
	if err != nil {
		if db.IsNotFound(err) {
			return PublicChampionshipGameData{}, ErrPublicLinkNotFound
		}
		return PublicChampionshipGameData{}, err
	}

	var teamIDs []int64
	if game.HomeTeamID != nil {
		teamIDs = append(teamIDs, *game.HomeTeamID)
	}
	if game.AwayTeamID != nil && (game.HomeTeamID == nil || *game.AwayTeamID != *game.HomeTeamID) {
		teamIDs = append(teamIDs, *game.AwayTeamID)
	}

	var teams []models.ChampionshipTeam
	if len(teamIDs) > 0 {
		teams, err = Query[models.ChampionshipTeam](tenantCtx, func(q *Filter[models.ChampionshipTeam]) *Filter[models.ChampionshipTeam] {
			return q.WhereEq("championship_id", champ.ID).WhereIn("id", teamIDs)
		}).OrderBy("name").OrderBy("id").Get(tenantCtx)
		if err != nil {
			return PublicChampionshipGameData{}, err
		}
	}

	events, err := Query[models.ChampionshipGameEvent](tenantCtx, func(q *Filter[models.ChampionshipGameEvent]) *Filter[models.ChampionshipGameEvent] {
		return q.WhereEq("championship_id", champ.ID).WhereEq("championship_game_id", game.ID)
	}).OrderBy("id").Get(tenantCtx)
	if err != nil {
		return PublicChampionshipGameData{}, err
	}

	seenPlayers := make(map[int64]struct{}, len(events)*2)
	playerIDs := make([]int64, 0, len(events)*2)
	addPlayerID := func(id *int64) {
		if id == nil {
			return
		}
		if _, ok := seenPlayers[*id]; ok {
			return
		}
		seenPlayers[*id] = struct{}{}
		playerIDs = append(playerIDs, *id)
	}
	for _, ev := range events {
		addPlayerID(ev.PrimaryPlayerID)
		addPlayerID(ev.FirstAssistPlayerID)
		addPlayerID(ev.SecondAssistPlayerID)
	}

	var players []models.ChampionshipPlayer
	if len(playerIDs) > 0 {
		players, err = Query[models.ChampionshipPlayer](tenantCtx, func(q *Filter[models.ChampionshipPlayer]) *Filter[models.ChampionshipPlayer] {
			return q.WhereEq("championship_id", champ.ID).WhereIn("id", playerIDs)
		}).OrderBy("id").Get(tenantCtx)
		if err != nil {
			return PublicChampionshipGameData{}, err
		}
	}

	return PublicChampionshipGameData{
		Championship: champ,
		Game:         game,
		Teams:        teams,
		Events:       events,
		Players:      players,
	}, nil
}
