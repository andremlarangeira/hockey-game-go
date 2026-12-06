package rules

import (
	"fmt"

	"go.laravel.com/auth"
	"go.laravel.com/hash"
	"go.laravel.com/model"
	"go.laravel.com/validation/rule"
)

const (
	InvalidCredentialsMessage = "Essas credenciais não foram encontradas em nossos registros."
	PasswordUpdatedMessage    = "Senha atualizada."
	SessionExpiredMessage     = "A página expirou. Tente novamente."
	TooManyLoginAttempts      = "Muitas tentativas de login. Tente novamente em :seconds segundos."

	PlayerCreatedMessage      = "Jogador cadastrado."
	PlayerUpdatedMessage      = "Jogador atualizado."
	PlayerArchivedMessage     = "Jogador arquivado."
	PlayerRestoredMessage     = "Jogador restaurado."
	TeamUpdatedMessage        = "Time atualizado. As cores já estão valendo."
	PlayerJerseyUniqueMessage = "Já existe um jogador com esse número."
	DrawMinPlayersMessage     = "Marque pelo menos 2 jogadores presentes para sortear."
	InvalidJSONBodyMessage    = "O corpo da requisição não é um JSON válido."
	InvalidDataMessage        = "Os dados informados são inválidos."
)

func Required() rule.Check {
	return rule.Required.Message("O campo :attribute é obrigatório.")
}

func Email() rule.Check {
	return rule.Email.Message("Informe um :attribute válido.")
}

func Min(n int) rule.Check {
	return rule.Min(n).Message("O campo :attribute deve ter pelo menos :min caracteres.")
}

func Max(n int) rule.Check {
	return rule.Max(n).Message("O campo :attribute não pode ter mais de :max caracteres.")
}

func MaxItems(n int) rule.Check {
	return rule.Max(n).Message("O campo :attribute não pode ter mais de :max itens.")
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
