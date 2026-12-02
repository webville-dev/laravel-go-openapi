package factories

import (
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/factory"

	"app/models"
)

var Post = factory.New(func(fake *factory.Faker) models.Post {
	return models.Post{
		Title:       strings.TrimSuffix(fake.Sentence(), "."),
		Slug:        fake.Unique().Slug(),
		Body:        new(fake.Paragraph()),
		Status:      models.PostPublished,
		Tags:        db.NewJSON([]string{"go", "laravel"}),
		PublishedAt: new(fake.Now()),
	}
}).For("user", User)

func Draft(_ *factory.Faker, post *models.Post) {
	post.Status = models.PostDraft
	post.PublishedAt = nil
}
