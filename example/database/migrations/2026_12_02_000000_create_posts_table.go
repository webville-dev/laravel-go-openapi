package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createPostsTable(ctx context.Context) error {
	err := schema.Alter(ctx, "users", func(table *schema.Blueprint) {
		table.String("api_token").Nullable().Unique()
	})
	if err != nil {
		return err
	}

	return schema.Create(ctx, "posts", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("user_id").Constrained().CascadeOnDelete()
		table.String("title")
		table.String("slug").Unique()
		table.Text("body").Nullable()
		table.String("status")
		table.JSON("tags")
		table.String("cover").Nullable()
		table.Timestamp("published_at").Nullable()
		table.Timestamps()
		table.Index("status", "published_at")
	})
}
