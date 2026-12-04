package models

import (
	"context"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/db"
)

// PostStatus is where a post is in its life.
type PostStatus string

const (
	// PostDraft is a post that only its author can read.
	PostDraft PostStatus = "draft"
	// PostPublished is a post that everyone can read.
	PostPublished PostStatus = "published"
	// PostArchived is a post that is no longer listed.
	PostArchived PostStatus = "archived"
)

// Post is an article that a user wrote.
type Post struct {
	ID     int64 `json:"id"`
	UserID int64 `json:"user_id"`
	// Title is the headline shown in lists and at the top of the post.
	Title string `json:"title"`
	// Slug identifies the post in URLs, such as "hello-world".
	Slug string `json:"slug"`
	// Body is the post's text in Markdown, or null for a post with only a
	// title.
	Body   *string    `json:"body"`
	Status PostStatus `json:"status"`
	// Tags are the topics the post is filed under.
	Tags db.JSON[[]string] `json:"tags"`
	// Cover is the path of the post's cover image, or null without one.
	Cover *string `json:"cover"`
	// PublishedAt is when the post was published, or null for a draft.
	PublishedAt *time.Time `json:"published_at"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`

	// User is the post's author, when the response includes them.
	User *User `json:"user,omitzero" model:"belongs_to"`
}

// ChangePost lets a post's author change or delete it.
func ChangePost(post *Post) auth.Ability[User] {
	return func(_ context.Context, user *User) error {
		return auth.Allow(user.ID == post.UserID)
	}
}
