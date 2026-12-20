package rules

import (
	"context"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"strings"
	"time"

	_ "golang.org/x/image/webp"

	"go.laravel.com/auth"
	"go.laravel.com/hash"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
)

const (
	InvalidCredentialsMessage = "Essas credenciais não foram encontradas em nossos registros."
	PasswordUpdatedMessage    = "Senha atualizada."
	SessionExpiredMessage     = "A página expirou. Tente novamente."
	TooManyLoginAttempts      = "Muitas tentativas de login. Tente novamente em :seconds segundos."

	PlayerCreatedMessage         = "Jogador cadastrado."
	PlayerUpdatedMessage         = "Jogador atualizado."
	PlayerArchivedMessage        = "Jogador arquivado."
	PlayerRestoredMessage        = "Jogador restaurado."
	TeamUpdatedMessage           = "Time atualizado. As cores já estão valendo."
	MatchDeletedMessage          = "Partida excluída com sucesso."
	PublicLinkEnabledMessage     = "Link público ativado."
	PublicLinkRegeneratedMessage = "Link público regenerado."
	PublicLinkDisabledMessage    = "Link público desativado."
	PlayerJerseyUniqueMessage    = "Já existe um jogador com esse número."
	DrawMinPlayersMessage        = "Marque pelo menos 2 jogadores presentes para sortear."
	InvalidJSONBodyMessage       = "O corpo da requisição não é um JSON válido."
	InvalidDataMessage           = "Os dados informados são inválidos."

	ChampionshipCreatedMessage          = "Campeonato criado com sucesso."
	ChampionshipUpdatedMessage          = "Dados do campeonato atualizados."
	ChampionshipRulesUpdatedMessage     = "Regras do campeonato atualizadas."
	ChampionshipTeamCreatedMessage      = "Equipe inscrita no campeonato."
	ChampionshipTeamUpdatedMessage      = "Equipe atualizada."
	ChampionshipTeamDeletedMessage      = "Equipe removida do campeonato."
	ChampionshipPlayerCreatedMessage    = "Jogador inscrito na equipe."
	ChampionshipPlayerUpdatedMessage    = "Jogador atualizado."
	ChampionshipPlayerDeletedMessage    = "Jogador removido da equipe."
	ChampionshipGroupsDrawnMessage      = "Grupos sorteados e jogos gerados."
	ChampionshipTieResolvedMessage      = "Desempate manual registrado na auditoria."
	ChampionshipBracketGeneratedMessage = "Chave do mata-mata gerada com sucesso."
	ChampionshipGameScheduledMessage    = "Agendamento da partida atualizado."
	ChampionshipGameStartedMessage      = "Partida iniciada."
	ChampionshipGoalRecordedMessage     = "Gol registrado na súmula."
	ChampionshipShootoutRecordedMessage = "Cobrança de shootout registrada."
	ChampionshipEventRemovedMessage     = "Evento removido da súmula."
	ChampionshipGameFinishedMessage     = "Partida encerrada e classificação atualizada."
	ChampionshipGameReopenedMessage     = "Partida reaberta para retificação."
)

func Required() rule.Check {
	return rule.Required.Message("O campo :attribute é obrigatório.")
}

func Present() rule.Check {
	return rule.Present.Message("O campo :attribute deve estar presente.")
}

func Email() rule.Check {
	return rule.Email.Message("Informe um :attribute válido.")
}

func UUID() rule.Check {
	return rule.UUID.Message("O campo :attribute deve ser um UUID válido.")
}

func URL() rule.Check {
	return rule.URL.Message("O campo :attribute deve ser uma URL válida.")
}

func Min(n int) rule.Check {
	return rule.Min(n).Message("O campo :attribute deve ter pelo menos :min caracteres.")
}

func Max(n int) rule.Check {
	return rule.Max(n).Message("O campo :attribute não pode ter mais de :max caracteres.")
}

func MinInt(n int) rule.Check {
	return rule.Min(n).Message("O campo :attribute deve ser pelo menos :min.")
}

func MaxInt(n int) rule.Check {
	return rule.Max(n).Message("O campo :attribute não pode ser maior que :max.")
}

func MinItems(n int) rule.Check {
	return rule.Min(n).Message("O campo :attribute deve ter pelo menos :min itens.")
}

func MaxItems(n int) rule.Check {
	return rule.Max(n).Message("O campo :attribute não pode ter mais de :max itens.")
}

// ParseFlexibleDateTime parses ISO-8601/RFC3339 or SQL/date timestamps into UTC.
func ParseFlexibleDateTime(raw string) (time.Time, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return time.Time{}, false
	}

	layoutsWithTZ := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05.999999999Z07:00",
		"2006-01-02 15:04:05.999999999-07:00",
		"2006-01-02T15:04:05.999999999Z07:00",
	}
	for _, layout := range layoutsWithTZ {
		if t, err := time.Parse(layout, trimmed); err == nil {
			return t.UTC(), true
		}
	}

	layoutsUTC := []string{
		"2006-01-02 15:04:05.999999999",
		"2006-01-02 15:04:05",
		"2006-01-02 15:04",
		"2006-01-02T15:04:05.999999999",
		"2006-01-02T15:04:05",
		"2006-01-02T15:04",
		"2006-01-02",
	}
	for _, layout := range layoutsUTC {
		if t, err := time.ParseInLocation(layout, trimmed, time.UTC); err == nil {
			return t.UTC(), true
		}
	}

	return time.Time{}, false
}

// DateTimeLike validates timestamps accepted by PHP's date rule (ISO-8601/RFC3339/SQL/date).
func DateTimeLike() validation.Rule {
	return rule.Func(func(_ context.Context, field validation.Field) error {
		if _, ok := ParseFlexibleDateTime(field.String()); !ok {
			return field.Fail("O campo :attribute não contém uma data válida.")
		}
		return nil
	})
}

func BetweenInt(min, max int) rule.Check {
	return rule.Between(min, max).Message("O campo :attribute deve estar entre :min e :max.")
}

func BetweenNum(min, max float64) rule.Check {
	return rule.Between(min, max).Message("O campo :attribute deve estar entre :min e :max.")
}

func MultipleOf(step float64) rule.Check {
	return rule.MultipleOf(step).Message("O campo :attribute deve ser múltiplo de :value.")
}

func HexColor() rule.Check {
	return rule.Regex(`^#[0-9A-Fa-f]{6}$`).Message("O campo :attribute deve ser uma cor hexadecimal válida (#RRGGBB).")
}

func Image() rule.Check {
	return rule.Image.Message("O arquivo de :attribute deve ser uma imagem válida.")
}

func Mimes(types ...string) rule.Check {
	return rule.Mimes(types...).Message("O arquivo de :attribute deve ser do tipo: :values.")
}

func FileMaxKB(kb int) rule.Check {
	return rule.Max(kb).Message("O arquivo de :attribute não pode ser maior que :max KB.")
}

func FileTooLargeMessage(label string, maxMB int) string {
	return fmt.Sprintf("O arquivo de %s não pode ser maior que %d MB.", label, maxMB)
}

func Confirmed() rule.Check {
	return rule.Confirmed.Message("A confirmação de :attribute não confere.")
}

func PasswordMaxBytes() hash.PasswordRule {
	return hash.Password.Message("A :attribute não pode ultrapassar :max bytes.")
}

func CurrentPassword() auth.CurrentPasswordRule {
	return auth.CurrentPassword.Message("A senha atual está incorreta.")
}

func Unique[T any](column ...string) model.UniqueRule[T] {
	return model.Unique[T](column...).Message("Este :attribute já está em uso.")
}

func In[T rule.Scalar](values ...T) rule.Check {
	return rule.In(values...).Message("O valor selecionado para :attribute é inválido.")
}

func Distinct() rule.Check {
	return rule.Distinct.Message("O campo :attribute possui valores duplicados.")
}

func AfterOrEqual(other any) rule.Check {
	return rule.AfterOrEqual(other).Message("O campo :attribute deve ser uma data igual ou posterior a :date.")
}

// ParseStrictBool accepts only true/false, numeric 0/1, or strings "0"/"1",
// rejecting coerced words like "false", "true", "yes", "no", "on", "off".
func ParseStrictBool(raw any) (bool, bool) {
	switch v := raw.(type) {
	case bool:
		return v, true
	case int:
		if v == 0 || v == 1 {
			return v == 1, true
		}
	case int64:
		if v == 0 || v == 1 {
			return v == 1, true
		}
	case float64:
		if !math.IsNaN(v) && !math.IsInf(v, 0) && (v == 0 || v == 1) {
			return v == 1, true
		}
	case string:
		switch strings.TrimSpace(v) {
		case "0":
			return false, true
		case "1":
			return true, true
		}
	}
	return false, false
}

// StrictBoolean rejects string booleans like "false", "true", "on", "yes", "no".
func StrictBoolean() validation.Rule {
	return rule.Func(func(_ context.Context, field validation.Field) error {
		if _, ok := ParseStrictBool(field.Value); !ok {
			return field.Fail("O campo :attribute deve ser verdadeiro ou falso.")
		}
		return nil
	})
}

// MaxRasterImageDimension is the maximum allowed width or height (in pixels) for uploaded raster images.
const MaxRasterImageDimension = 4096

// ValidRasterImage decodes the uploaded image header with stdlib/webp decoders to confirm
// it is genuinely a JPG, PNG, or WEBP raster image within MaxRasterImageDimension bounds
// (beyond magic bytes or MIME sniffing).
func ValidRasterImage() validation.Rule {
	return rule.Func(func(_ context.Context, field validation.Field) error {
		file, ok := field.File()
		if !ok {
			return field.Fail("O arquivo de :attribute deve ser uma imagem raster válida (JPG, PNG ou WEBP).")
		}
		f, err := file.Open()
		if err != nil {
			return field.Fail("O arquivo de :attribute deve ser uma imagem raster válida (JPG, PNG ou WEBP).")
		}
		defer f.Close()

		cfg, format, err := image.DecodeConfig(f)
		if err != nil {
			return field.Fail("O arquivo de :attribute deve ser uma imagem raster válida (JPG, PNG ou WEBP).")
		}
		switch format {
		case "jpeg", "png", "webp":
		default:
			return field.Fail("O arquivo de :attribute deve ser uma imagem raster válida (JPG, PNG ou WEBP).")
		}
		if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > MaxRasterImageDimension || cfg.Height > MaxRasterImageDimension {
			return field.Fail(fmt.Sprintf(
				"As dimensões da imagem de :attribute não podem ultrapassar %dx%d pixels.",
				MaxRasterImageDimension,
				MaxRasterImageDimension,
			))
		}
		return nil
	})
}
