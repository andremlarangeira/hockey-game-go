package factories

import (
	"go.laravel.com/factory"

	"app/models"
)

var ChampionshipAuditLog = factory.New(func(fake *factory.Faker) models.ChampionshipAuditLog {
	reason := "Ação registrada para auditoria"

	return models.ChampionshipAuditLog{
		Action:     "groups_drawn",
		Reason:     &reason,
		RecordedAt: fake.Now(),
	}
}).For(Championship, "championship").AfterMaking(func(logEntry *models.ChampionshipAuditLog) {
	if logEntry.Championship != nil {
		if logEntry.UserID == 0 {
			logEntry.UserID = logEntry.Championship.UserID
		}
		if logEntry.ActorUserID == 0 {
			logEntry.ActorUserID = logEntry.Championship.UserID
		}
	}
})
