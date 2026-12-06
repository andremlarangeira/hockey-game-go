package seeders

import laravel "go.laravel.com"

var All = []laravel.Seeder{
	{Name: "demo", Run: demo, WithoutEvents: true},
}
