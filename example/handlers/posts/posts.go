// Package posts is the articles that users write and publish.
package posts

import (
	"cmp"
	"net/http"

	"go.laravel.com/auth"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/models"
)

// IndexFilters narrows and orders the list of posts.
type IndexFilters struct {
	// Status lists the posts in this status instead of the published ones.
	Status models.PostStatus `json:"status"`
	// Search keeps the posts whose title contains this text.
	Search string `json:"search"`
	// Sort orders the list.
	Sort string `json:"sort"`
}

func (f *IndexFilters) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Status, rule.In(models.PostPublished, models.PostArchived)),
		rule.Field(&f.Search, rule.Max(100)),
		rule.Field(&f.Sort, rule.In("newest", "oldest", "title")),
	)
}

// Index lists the posts that everyone can read, a page at a time.
//
// Drafts are never listed. Each post comes with its author.
func Index(r *web.Request) *web.Response {
	filters := IndexFilters{Sort: "newest"}
	if err := r.QueryInto(&filters); err != nil {
		return web.Fail(err)
	}

	query := model.Query[models.Post]().With("user").
		WhereEq("status", cmp.Or(filters.Status, models.PostPublished))
	if filters.Search != "" {
		query = query.Where("title", "like", "%"+filters.Search+"%")
	}
	switch filters.Sort {
	case "oldest":
		query = query.OrderBy("published_at").OrderBy("id")
	case "title":
		query = query.OrderBy("title").OrderBy("id")
	default:
		query = query.OrderByDesc("published_at").OrderByDesc("id")
	}

	page, err := query.Paginate(r, r.Page(15))
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(page)
}

// Show shows one post by its slug.
func Show(r *web.Request) *web.Response {
	post, err := model.Query[models.Post]().With("user").FromRoute(r, "post")
	if err != nil {
		return web.Fail(err)
	}
	if post.Status == models.PostDraft {
		return web.Abort(http.StatusNotFound)
	}

	return web.JSON(post)
}

// StorePost is a new post.
type StorePost struct {
	// Title is the headline shown in lists and at the top of the post.
	Title string `json:"title"`
	// Slug identifies the post in URLs. No other post may have it.
	Slug string `json:"slug"`
	// Body is the post's text in Markdown.
	Body *string `json:"body"`
	// Status says whether to publish the post now or keep it as a draft.
	Status models.PostStatus `json:"status"`
	// Tags are the topics to file the post under.
	Tags []string `json:"tags"`
}

func (f *StorePost) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Title, rule.Required, rule.Between(3, 120)),
		rule.Field(&f.Slug, rule.Required, rule.Max(80), rule.Regex(`^[a-z0-9]+(?:-[a-z0-9]+)*$`), model.Unique[models.Post]()),
		rule.Field(&f.Body, rule.Max(20000)),
		rule.Field(&f.Status, rule.Required, rule.In(models.PostDraft, models.PostPublished)),
		rule.Field(&f.Tags, rule.Max(5), rule.Each(rule.Required, rule.Max(30), rule.Distinct)),
	)
}

// Store creates a post written by the signed-in user.
func Store(r *web.Request) *web.Response {
	form, err := r.Validate[StorePost]()
	if err != nil {
		return web.Fail(err)
	}

	post := models.Post{
		UserID: r.User[models.User]().ID,
		Title:  form.Title,
		Slug:   form.Slug,
		Body:   form.Body,
		Status: form.Status,
		Tags:   db.NewJSON(append([]string{}, form.Tags...)),
	}
	if post.Status == models.PostPublished {
		post.PublishedAt = new(date.Now(r))
	}
	if err := model.Create(r, &post); err != nil {
		return web.Fail(err)
	}

	return web.Created(post)
}

// UpdatePost changes the fields of a post that the request sends, and
// leaves the others as they are.
type UpdatePost struct {
	// Title is the headline shown in lists and at the top of the post.
	Title validation.Sometimes[string] `json:"title"`
	// Body is the post's text in Markdown. Send null to remove it.
	Body validation.Sometimes[*string] `json:"body"`
	// Status publishes, unpublishes, or archives the post.
	Status validation.Sometimes[models.PostStatus] `json:"status"`
	// Tags replaces the topics the post is filed under.
	Tags validation.Sometimes[[]string] `json:"tags"`
}

func (f *UpdatePost) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Title, rule.Required, rule.Between(3, 120)),
		rule.Field(&f.Body, rule.Max(20000)),
		rule.Field(&f.Status, rule.Required),
		rule.Field(&f.Tags, rule.Max(5), rule.Each(rule.Required, rule.Max(30), rule.Distinct)),
	)
}

// Update changes a post. Only its author may.
func Update(r *web.Request) *web.Response {
	post, err := own(r)
	if err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[UpdatePost]()
	if err != nil {
		return web.Fail(err)
	}

	values := db.Values{"title": form.Title, "body": form.Body}
	if tags, sent := form.Tags.Get(); sent {
		values["tags"] = db.NewJSON(append([]string{}, tags...))
	}
	if status, sent := form.Status.Get(); sent {
		values["status"] = status
		if status == models.PostPublished && post.PublishedAt == nil {
			values["published_at"] = date.Now(r)
		}
	}
	if err := model.Update(r, &post, values); err != nil {
		return web.Fail(err)
	}

	return web.JSON(post)
}

// Destroy deletes a post. Only its author may.
func Destroy(r *web.Request) *web.Response {
	post, err := own(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := model.Delete(r, &post); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// own finds the route's post, for the author who may change it.
func own(r *web.Request) (models.Post, error) {
	post, err := model.FromRoute[models.Post](r, "post")
	if err != nil {
		return post, err
	}

	return post, auth.Authorize(r, models.ChangePost(&post))
}
