package championships

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	_ "golang.org/x/image/webp"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/storage"

	domain "app/championships"
	"app/models"
	"app/services"
	"app/tenancy"
)

// Repository limits protecting per-championship memory and DB fan-out beyond pure domain caps.
const (
	MaxTeamsPerChampionship   = domain.MaxTeams
	MaxPlayersPerTeam         = 40
	MaxPlayersPerChampionship = 1000
	MaxEventsPerGame          = 2000
	MaxEventsPerChampionship  = 20000
	MaxLogoDimension          = 4096
)

// Engine orchestrates persistent championship operations inside database transactions
// with tenant-scoped locking, border enum parsing, and append-only audit logging.
type Engine struct {
	rnd func(min, max int) int
}

// New returns a Championship Engine using crypto/rand for random draws.
func New() *Engine {
	return &Engine{}
}

// WithRandom returns a shallow copy of Engine configured with a deterministic RNG for draws.
func (e *Engine) WithRandom(rnd func(min, max int) int) *Engine {
	cp := *e
	cp.rnd = rnd
	return &cp
}

type CreateChampionshipInput struct {
	Name     string
	City     string
	Venue    *string
	StartsOn *date.Date
	EndsOn   *date.Date
	Rules    *domain.Rules
}

type UpdateDetailsInput struct {
	Name     string
	City     string
	Venue    *string
	StartsOn *date.Date
	EndsOn   *date.Date
}

type LogoUpload struct {
	Filename    string
	ContentType string
	Data        []byte
}

type EnrollTeamInput struct {
	Name           string
	ShortName      *string
	PrimaryColor   string
	SecondaryColor string
	Logo           *LogoUpload
	SeedPot        *int
}

type UpdateTeamInput struct {
	Name           *string
	ShortName      *string
	PrimaryColor   *string
	SecondaryColor *string
	Logo           *LogoUpload
	SeedPot        *int
	ClearSeedPot   bool
	RemoveLogo     bool
}

type AddPlayerInput struct {
	Name         string
	JerseyNumber int
	Position     domain.PlayerPosition
	IsGoalkeeper bool
}

type UpdatePlayerInput struct {
	Name         *string
	JerseyNumber *int
	Position     *domain.PlayerPosition
	IsGoalkeeper *bool
}

type DrawGroupsInput struct {
	Redraw         bool
	Reason         string
	ExplicitGroups map[string][]int64
}

type ResolveTieInput struct {
	Group          string
	OrderedTeamIDs []int64
	Reason         string
}

type ScheduleGameInput struct {
	Venue       *string
	ScheduledAt *time.Time
}

type GoalInput struct {
	Side             domain.TeamSide
	ScorerID         int64
	AssistIDs        []int64
	Period           int
	Overtime         bool
	ElapsedSeconds   int
	RemainingSeconds int
	ClientUUID       *string
}

type ShootoutAttemptInput struct {
	Side       domain.TeamSide
	ShooterID  int64
	Scored     bool
	Round      int
	ClientUUID *string
}

type ReopenGameInput struct {
	Reason       string
	ResetBracket bool
}

func toDomainTeam(ctx context.Context, t models.ChampionshipTeam) domain.Team {
	groupCode := ""
	if t.GroupCode != nil {
		groupCode = *t.GroupCode
	}
	return domain.Team{
		ID:             t.ID,
		Name:           t.Name,
		LogoURL:        t.LogoURL(ctx),
		PrimaryColor:   t.PrimaryColor,
		GroupCode:      groupCode,
		GroupDrawOrder: t.GroupDrawOrder,
		SeedPot:        t.SeedPot,
	}
}

func toDomainTeams(ctx context.Context, rows []models.ChampionshipTeam) []domain.Team {
	out := make([]domain.Team, len(rows))
	for i, t := range rows {
		out[i] = toDomainTeam(ctx, t)
	}
	return out
}

func toDomainPlayer(p models.ChampionshipPlayer) (domain.Player, error) {
	pos, err := domain.ParsePlayerPosition(string(p.Position))
	if err != nil {
		return domain.Player{}, err
	}
	return domain.Player{
		ID:           p.ID,
		TeamID:       p.ChampionshipTeamID,
		Name:         p.Name,
		JerseyNumber: p.JerseyNumber,
		Position:     pos,
		IsGoalkeeper: p.IsGoalkeeper,
	}, nil
}

func toDomainPlayers(rows []models.ChampionshipPlayer) ([]domain.Player, error) {
	out := make([]domain.Player, len(rows))
	for i, p := range rows {
		dp, err := toDomainPlayer(p)
		if err != nil {
			return nil, err
		}
		out[i] = dp
	}
	return out, nil
}

func toDomainGame(g models.ChampionshipGame) (domain.Game, error) {
	phase, err := domain.ParseGamePhase(string(g.Phase))
	if err != nil {
		return domain.Game{}, err
	}
	status, err := domain.ParseGameStatus(string(g.Status))
	if err != nil {
		return domain.Game{}, err
	}
	groupCode := ""
	if g.GroupCode != nil {
		groupCode = *g.GroupCode
	}
	return domain.Game{
		ID:                g.ID,
		Phase:             phase,
		GroupCode:         groupCode,
		RoundNumber:       g.RoundNumber,
		LegNumber:         g.LegNumber,
		SlotKey:           g.SlotKey,
		BracketPosition:   g.BracketPosition,
		HomeSource:        g.HomeSource,
		AwaySource:        g.AwaySource,
		HomeTeamID:        g.HomeTeamID,
		AwayTeamID:        g.AwayTeamID,
		Status:            status,
		IsBye:             g.IsBye,
		HomeRegularScore:  g.HomeRegularScore,
		AwayRegularScore:  g.AwayRegularScore,
		WentToOvertime:    g.WentToOvertime,
		WentToShootout:    g.WentToShootout,
		HomeShootoutScore: g.HomeShootoutScore,
		AwayShootoutScore: g.AwayShootoutScore,
		WinnerTeamID:      g.WinnerTeamID,
	}, nil
}

func toDomainGames(rows []models.ChampionshipGame) ([]domain.Game, error) {
	out := make([]domain.Game, len(rows))
	for i, g := range rows {
		dg, err := toDomainGame(g)
		if err != nil {
			return nil, err
		}
		out[i] = dg
	}
	if err := domain.ValidateGames(out); err != nil {
		return nil, err
	}
	return out, nil
}

func toDomainEvent(ev models.ChampionshipGameEvent) (domain.GameEvent, error) {
	evType, err := domain.ParseGameEventType(string(ev.Type))
	if err != nil {
		return domain.GameEvent{}, err
	}
	var side domain.TeamSide
	if ev.Side != nil {
		parsedSide, err := domain.ParseTeamSide(string(*ev.Side))
		if err != nil {
			return domain.GameEvent{}, err
		}
		side = parsedSide
	}
	markType := ""
	if ev.PeriodMarkType != nil {
		markType = *ev.PeriodMarkType
	}
	shootoutScored := false
	if ev.ShootoutScored != nil {
		shootoutScored = *ev.ShootoutScored
	}
	return domain.GameEvent{
		GameID:               ev.ChampionshipGameID,
		Type:                 evType,
		Side:                 side,
		PrimaryPlayerID:      ev.PrimaryPlayerID,
		FirstAssistPlayerID:  ev.FirstAssistPlayerID,
		SecondAssistPlayerID: ev.SecondAssistPlayerID,
		IsOvertime:           ev.IsOvertime,
		ShootoutScored:       shootoutScored,
		PeriodMarkType:       markType,
		Deleted:              ev.IsDeleted(),
	}, nil
}

func toDomainEvents(rows []models.ChampionshipGameEvent) ([]domain.GameEvent, error) {
	out := make([]domain.GameEvent, len(rows))
	for i, ev := range rows {
		de, err := toDomainEvent(ev)
		if err != nil {
			return nil, err
		}
		out[i] = de
	}
	return out, nil
}

func validateRasterLogo(logo *LogoUpload) (string, error) {
	if logo == nil {
		return "", nil
	}
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(logo.Filename)), ".")
	contentType := strings.ToLower(strings.TrimSpace(logo.ContentType))
	sniff := strings.ToLower(http.DetectContentType(logo.Data))
	head := strings.ToLower(strings.TrimSpace(string(logo.Data[:min(len(logo.Data), 512)])))

	if ext == "svg" ||
		strings.Contains(contentType, "svg") ||
		strings.Contains(sniff, "svg") ||
		strings.Contains(head, "<svg") {
		return "", domain.NewError(domain.KindInvalidInput, "Arquivos SVG não são permitidos para o escudo da equipe. Envie JPG, PNG ou WEBP.")
	}

	var canonicalExt string
	switch ext {
	case "jpg", "jpeg":
		canonicalExt = "jpg"
	case "png":
		canonicalExt = "png"
	case "webp":
		canonicalExt = "webp"
	case "":
		switch sniff {
		case "image/jpeg":
			canonicalExt = "jpg"
		case "image/png":
			canonicalExt = "png"
		case "image/webp":
			canonicalExt = "webp"
		}
	default:
		return "", domain.NewError(domain.KindInvalidInput, "Formato de escudo inválido. Envie apenas imagens JPG, PNG ou WEBP.")
	}

	if canonicalExt == "" {
		return "", domain.NewError(domain.KindInvalidInput, "Formato de escudo inválido. Envie apenas imagens JPG, PNG ou WEBP.")
	}

	if contentType != "" {
		switch contentType {
		case "image/jpeg", "image/jpg", "image/png", "image/webp":
		default:
			return "", domain.NewError(domain.KindInvalidInput, "Formato de imagem inválido para o escudo. Envie apenas imagens JPG, PNG ou WEBP.")
		}
	}

	if len(logo.Data) == 0 {
		return "", domain.NewError(domain.KindInvalidInput, "Formato de imagem inválido para o escudo. Envie apenas imagens JPG, PNG ou WEBP.")
	}

	if !hasValidRasterMagic(canonicalExt, logo.Data) {
		return "", domain.NewError(domain.KindInvalidInput, "Formato de imagem inválido para o escudo. Envie apenas imagens JPG, PNG ou WEBP.")
	}

	cfg, format, err := image.DecodeConfig(bytes.NewReader(logo.Data))
	if err != nil {
		return "", domain.NewError(domain.KindInvalidInput, "Formato de imagem inválido para o escudo. Envie apenas imagens JPG, PNG ou WEBP.")
	}
	switch format {
	case "jpeg", "png", "webp":
	default:
		return "", domain.NewError(domain.KindInvalidInput, "Formato de imagem inválido para o escudo. Envie apenas imagens JPG, PNG ou WEBP.")
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > MaxLogoDimension || cfg.Height > MaxLogoDimension {
		return "", domain.NewError(domain.KindInvalidInput, fmt.Sprintf("As dimensões do escudo não podem ultrapassar %dx%d pixels.", MaxLogoDimension, MaxLogoDimension))
	}

	return canonicalExt, nil
}

func hasValidRasterMagic(ext string, data []byte) bool {
	switch ext {
	case "png":
		return len(data) >= 8 && bytes.Equal(data[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})
	case "jpg":
		return len(data) >= 3 && data[0] == 0xff && data[1] == 0xd8 && data[2] == 0xff
	case "webp":
		return len(data) >= 12 && bytes.Equal(data[:4], []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP"))
	default:
		return false
	}
}

func storeRasterLogo(ctx context.Context, userID int64, logo *LogoUpload) (string, error) {
	ext, err := validateRasterLogo(logo)
	if err != nil {
		return "", err
	}

	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", fmt.Errorf("generate logo filename: %w", err)
	}

	relPath := fmt.Sprintf("championships/%d/logos/%s.%s", userID, hex.EncodeToString(buf[:]), ext)
	disk := storage.Use(services.MediaDiskName(ctx))
	if err := disk.Put(ctx, relPath, logo.Data); err != nil {
		return "", domain.NewError(domain.KindDomainRule, "Não foi possível salvar o escudo da equipe.")
	}
	return relPath, nil
}

func deleteMediaPath(ctx context.Context, path string) {
	if path == "" {
		return
	}
	disk := storage.Use(services.MediaDiskName(ctx))
	_ = disk.Delete(ctx, path)
}

func writeAuditLog(
	ctx context.Context,
	championshipID int64,
	gameID *int64,
	action string,
	reason *string,
	beforeSnapshot models.AuditSnapshot,
	afterSnapshot models.AuditSnapshot,
	recordedAt time.Time,
) error {
	var beforeJSON *db.JSON[models.AuditSnapshot]
	if beforeSnapshot != nil {
		j := db.NewJSON(beforeSnapshot)
		beforeJSON = &j
	}
	var afterJSON *db.JSON[models.AuditSnapshot]
	if afterSnapshot != nil {
		j := db.NewJSON(afterSnapshot)
		afterJSON = &j
	}

	entry := models.ChampionshipAuditLog{
		ChampionshipID:     championshipID,
		ChampionshipGameID: gameID,
		Action:             action,
		Reason:             reason,
		BeforeSnapshot:     beforeJSON,
		AfterSnapshot:      afterJSON,
		RecordedAt:         recordedAt,
	}
	return tenancy.Create(ctx, &entry)
}

func gameSnapshot(game models.ChampionshipGame, championshipStatus domain.ChampionshipStatus) models.AuditSnapshot {
	var finishedAt any
	if game.FinishedAt != nil {
		finishedAt = game.FinishedAt.UTC().Format(time.RFC3339)
	}
	return models.AuditSnapshot{
		"game_id":             game.ID,
		"slot_key":            game.SlotKey,
		"phase":               string(game.Phase),
		"status":              string(game.Status),
		"home_team_id":        game.HomeTeamID,
		"away_team_id":        game.AwayTeamID,
		"home_regular_score":  game.HomeRegularScore,
		"away_regular_score":  game.AwayRegularScore,
		"went_to_overtime":    game.WentToOvertime,
		"went_to_shootout":    game.WentToShootout,
		"home_shootout_score": game.HomeShootoutScore,
		"away_shootout_score": game.AwayShootoutScore,
		"winner_team_id":      game.WinnerTeamID,
		"finished_at":         finishedAt,
		"championship_status": string(championshipStatus),
	}
}

func trimOptionalString(v *string) *string {
	if v == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*v)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

func nowUTC(ctx context.Context) time.Time {
	return date.Now(ctx).UTC()
}
