package migrations

import "go.laravel.com/db"

var All = []db.Migration{
	{Name: "0001_01_01_000000_create_users_table", Run: createUsersTable},
	{Name: "0001_01_01_000001_create_cache_table", Run: createCacheTable},
	{Name: "2026_11_05_000001_create_players_table", Run: createPlayersTable},
	{Name: "2026_11_05_000002_create_matches_table", Run: createMatchesTable},
	{Name: "2026_11_05_000003_create_goals_table", Run: createGoalsTable},
	{Name: "2026_11_05_000004_create_match_players_table", Run: createMatchPlayersTable},
	{Name: "2026_11_11_000001_create_championships_table", Run: createChampionshipsTable},
	{Name: "2026_11_11_000002_create_championship_teams_table", Run: createChampionshipTeamsTable},
	{Name: "2026_11_11_000003_create_championship_players_table", Run: createChampionshipPlayersTable},
	{Name: "2026_11_11_000004_create_championship_games_table", Run: createChampionshipGamesTable},
	{Name: "2026_11_11_000005_create_championship_game_events_table", Run: createChampionshipGameEventsTable},
	{Name: "2026_11_11_000006_create_championship_audit_logs_table", Run: createChampionshipAuditLogsTable},
	{Name: "2026_11_28_000006_create_player_relinks_table", Run: createPlayerRelinksTable},
	{Name: "2026_12_06_000001_scope_matches_client_uuid_unique_by_user", Run: scopeMatchesClientUUIDUniqueByUser},
	{Name: "2026_12_06_000002_backfill_match_players_from_matches_roster", Run: backfillMatchPlayersFromMatchesRoster},
	{Name: "2026_12_06_000003_relink_orphan_player_stats", Run: relinkOrphanPlayerStats},
}
