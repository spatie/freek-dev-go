package models

import "time"

type Talk struct {
	ID          int64     `json:"id"`
	Title       string    `json:"title"`
	Location    string    `json:"location"`
	PresentedAt time.Time `json:"presented_at"`
	VideoLink   *string   `json:"video_link"`
	SlidesLink  *string   `json:"slides_link"`
	JoindinLink *string   `json:"joindin_link"`
}

type Video struct {
	ID        int64      `json:"id"`
	Title     string     `json:"title"`
	Text      string     `json:"text"`
	Embed     string     `json:"embed"`
	HTML      *string    `json:"html"`
	CreatedAt *time.Time `json:"created_at"`
}

type Link struct {
	ID          int64      `json:"id"`
	UserID      int64      `json:"user_id"`
	Title       string     `json:"title"`
	Slug        string     `json:"slug"`
	Text        *string    `json:"text"`
	URL         string     `json:"url"`
	Status      string     `json:"status"`
	PublishDate *time.Time `json:"publish_date"`
	CreatedAt   *time.Time `json:"created_at"`
}

type Ad struct {
	ID           int64     `json:"id"`
	HTML         *string   `json:"html"`
	StartsAt     time.Time `json:"starts_at"`
	EndsAt       time.Time `json:"ends_at"`
	DisplayOnURL *string   `json:"display_on_url"`
}
