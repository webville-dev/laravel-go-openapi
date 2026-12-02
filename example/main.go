package main

import (
	laravel "go.laravel.com"

	"app/bootstrap"
)

//go:generate go run . openapi:generate

func main() {
	laravel.Run(bootstrap.Options())
}
