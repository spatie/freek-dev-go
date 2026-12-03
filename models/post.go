package models

import (
	"fmt"
	"time"

	tags "github.com/spatie/laravel-tags-go"
	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/model"
)

type Post struct {
	ID                int64               `json:"id"`
	Title             string              `json:"title"`
	Slug              string              `json:"slug"`
	Text              *string             `json:"text"`
	HTML              *string             `json:"html"`
	Author            string              `json:"author"`
	PublishDate       *time.Time          `json:"publish_date"`
	Published         bool                `json:"published"`
	Archived          bool                `json:"archived"`
	OriginalContent   bool                `json:"original_content"`
	ExternalURL       *string             `json:"external_url"`
	SubmittedByUserID *int64              `json:"submitted_by_user_id"`
	SharedTweetURL    *string             `json:"shared_tweet_url"`
	SharedTweetText   *string             `json:"shared_tweet_text"`
	SharedTweetAuthor *string             `json:"shared_tweet_author"`
	SeriesSlug        *string             `json:"series_slug"`
	RelatedPostIDs    *db.JSON[[]int64]   `json:"related_post_ids" db:"related_post_ids"`
	Embedding         *db.JSON[[]float64] `json:"-"`
	PreviewSecret     string              `json:"-"`
	Tags              []tags.Tag          `json:"tags,omitzero" model:"morph_to_many,name=taggable"`
}

func (p Post) Path() string    { return fmt.Sprintf("/%d-%s", p.ID, p.Slug) }
func (Post) MorphName() string { return `App\Models\Post` }

func Published() *model.Builder[Post] {
	return model.Query[Post]().Where("published", "=", true).Where("archived", "=", false).
		OrderByDesc("publish_date").OrderByDesc("id")
}

type User struct {
	ID              int64      `json:"id"`
	Name            string     `json:"name"`
	Email           string     `json:"email"`
	Password        string     `json:"-"`
	RememberToken   *string    `json:"-"`
	EmailVerifiedAt *time.Time `json:"email_verified_at"`
	TwitterHandle   *string    `json:"twitter_handle"`
	Admin           bool       `json:"admin"`
}

func (User) MorphName() string { return `App\Models\User` }

func ManageBlog() auth.Ability[User] {
	return func(user *User) error { return auth.Allow(user.Email == "freek@spatie.be") }
}

type NewsletterCampaign struct {
	ID            int64     `json:"id"`
	Name          string    `json:"name"`
	Slug          string    `json:"slug"`
	EditionNumber int64     `json:"edition_number"`
	WebViewHTML   string    `json:"web_view_html"`
	SentAt        time.Time `json:"sent_at"`
}

type NewsletterTestimonial struct {
	ID          int64   `json:"id"`
	Text        string  `json:"text"`
	AuthorName  string  `json:"author_name"`
	AuthorTitle *string `json:"author_title"`
	AuthorURL   *string `json:"author_url"`
	AvatarURL   *string `json:"avatar_url"`
	IsActive    bool    `json:"is_active"`
}
