package main

import (
	laravel "go.laravel.com"

	"github.com/spatie/freek-dev-go/bootstrap"
)

func main() {
	laravel.Run(bootstrap.Options())
}
