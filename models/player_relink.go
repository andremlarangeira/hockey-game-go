package models

import "time"

type PlayerRelink struct {
	ID          int64      `json:"id"`
	TargetTable string     `json:"table_name" db:"table_name"`
	RowID       int64      `json:"row_id"`
	ColumnName  string     `json:"column_name"`
	PlayerID    int64      `json:"player_id"`
	CreatedAt   *time.Time `json:"created_at"`
}

func (PlayerRelink) TableName() string {
	return "player_relinks"
}
