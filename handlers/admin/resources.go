package admin

import "strings"

type Field struct {
	Name     string `json:"name"`
	Label    string `json:"label"`
	Kind     string `json:"kind"`
	Required bool   `json:"required"`
	Section  string `json:"section"`
}

type Resource struct {
	Slug       string   `json:"slug"`
	Table      string   `json:"-"`
	Label      string   `json:"label"`
	Singular   string   `json:"singular"`
	Group      string   `json:"group"`
	Fields     []Field  `json:"fields"`
	Columns    []string `json:"-"`
	Searchable []string `json:"searchable"`
	Sort       string   `json:"-"`
	Descending bool     `json:"-"`
}

func field(name, label, kind, section string, required bool) Field {
	return Field{name, label, kind, required, section}
}

var Resources = []Resource{
	{Slug: "posts", Table: "posts", Label: "Posts", Singular: "post", Group: "Content", Sort: "publish_date", Descending: true, Columns: []string{"title", "formatted_type", "publish_date", "published", "external_url", "original_content"}, Searchable: []string{"title", "text"}, Fields: []Field{
		field("shared_tweet_url", "Tweet URL", "url", "Share a tweet", false), field("shared_tweet_author", "Tweet author", "text", "Share a tweet", false), field("shared_tweet_text", "Tweet text", "textarea", "Share a tweet", false),
		field("title", "Title", "text", "Post", true), field("text", "Text / optional tweet commentary", "markdown", "Post", false), field("publish_date", "Publish date (Europe/Brussels)", "datetime-local", "Post", false), field("tags", "Tags (comma separated)", "tags", "Post", false),
		field("external_url", "External URL", "url", "Meta", false), field("published", "Published", "checkbox", "Meta", false), field("original_content", "Original content", "checkbox", "Meta", false), field("send_automated_tweet", "Send automated tweet", "checkbox", "Meta", false), field("submitted_by_user_id", "Submitted by", "user", "Meta", false), field("author_twitter_handle", "Author Twitter handle", "text", "Meta", false),
	}},
	{Slug: "links", Table: "links", Label: "Links", Singular: "link", Group: "Content", Sort: "created_at", Descending: true, Columns: []string{"title", "status", "created_at"}, Searchable: []string{"title"}, Fields: []Field{field("title", "Title", "text", "Link", false), field("url", "URL", "url", "Link", false), field("status", "Status", "readonly", "Link", false)}},
	{Slug: "ads", Table: "ads", Label: "Ads", Singular: "ad", Group: "Other", Sort: "starts_at", Descending: true, Columns: []string{"text", "starts_at", "ends_at"}, Fields: []Field{field("text", "Text", "markdown", "Ad", true), field("display_on_url", "Display on URL", "text", "Ad", false), field("starts_at", "Starts at", "date", "Ad", true), field("ends_at", "Ends at", "date", "Ad", true)}},
	{Slug: "tags", Table: "tags", Label: "Tags", Singular: "tag", Group: "Other", Sort: "id", Columns: []string{"name"}, Searchable: []string{"name"}, Fields: []Field{field("name", "Name", "text", "Tag", true)}},
	{Slug: "talks", Table: "talks", Label: "Talks", Singular: "talk", Group: "Other", Sort: "presented_at", Descending: true, Columns: []string{"title", "location", "presented_at"}, Searchable: []string{"title", "location"}, Fields: []Field{field("title", "Title", "text", "Talk", true), field("location", "Location", "text", "Talk", true), field("presented_at", "Presented at", "date", "Talk", true), field("video_link", "Video link", "url", "Talk", false), field("slides_link", "Slides link", "url", "Talk", false), field("joindin_link", "Joind.in link", "url", "Talk", false)}},
	{Slug: "videos", Table: "videos", Label: "Videos", Singular: "video", Group: "Other", Sort: "id", Columns: []string{"title"}, Fields: []Field{field("title", "Title", "text", "Video", true), field("text", "Text", "markdown", "Video", true), field("embed", "Embed HTML", "textarea", "Video", true)}},
	{Slug: "newsletter-testimonials", Table: "newsletter_testimonials", Label: "Testimonials", Singular: "testimonial", Group: "Other", Sort: "sort_order", Columns: []string{"avatar_url", "author_name", "text", "is_active", "sort_order"}, Searchable: []string{"author_name"}, Fields: []Field{field("text", "Text", "textarea", "Testimonial", true), field("author_name", "Author name", "text", "Testimonial", true), field("author_title", "Author title", "text", "Testimonial", false), field("author_url", "Author URL", "url", "Testimonial", false), field("avatar_url", "Avatar URL", "url", "Testimonial", false), field("is_active", "Active", "checkbox", "Testimonial", false), field("sort_order", "Sort order", "number", "Testimonial", false)}},
	{Slug: "users", Table: "users", Label: "Users", Singular: "user", Group: "Users", Sort: "created_at", Descending: true, Columns: []string{"name", "email", "created_at"}, Searchable: []string{"name", "email"}, Fields: []Field{field("name", "Name", "text", "User", true), field("email", "Email", "email", "User", true)}},
}

func resource(slug string) (Resource, bool) {
	for _, resource := range Resources {
		if resource.Slug == slug {
			return resource, true
		}
	}
	return Resource{}, false
}

func label(name string) string {
	switch name {
	case "formatted_type":
		return "Type"
	case "external_url":
		return "URL"
	case "original_content":
		return "Original"
	case "avatar_url":
		return "Avatar"
	}
	return strings.ToUpper(name[:1]) + strings.ReplaceAll(name[1:], "_", " ")
}
