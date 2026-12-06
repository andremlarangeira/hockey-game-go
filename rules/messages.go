package rules

import (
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
