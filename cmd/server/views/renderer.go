package views

import (
	"fmt"
	"html/template"
	"io"

	"aikisoft/recipe/cmd/server/models"
	templatefiles "aikisoft/recipe/templates"
)

// PageData contains common values rendered by the page templates.
type PageData struct {
	Errors    []string
	CSRFToken string
	LoggedIn  bool
	FirstName string
	Username  string
}

// RecipesPageData provides the common page state and recipe list to the view.
type RecipesPageData struct {
	PageData
	Recipes []models.Recipe
}

// Renderer parses and executes the application's HTML templates.
type Renderer struct {
	page *template.Template
}

// NewRenderer parses the embedded page templates.
func NewRenderer() (*Renderer, error) {
	page, err := template.ParseFS(templatefiles.FS,
		"home_improved.gohtml",
		"recipes_list.gohtml",
		"tailwind_improved.gohtml",
	)
	if err != nil {
		return nil, fmt.Errorf("parse HTML templates: %w", err)
	}
	return &Renderer{page: page}, nil
}

// RenderHome executes the home page template into w.
func (r *Renderer) RenderHome(w io.Writer, data PageData) error {
	if err := r.page.ExecuteTemplate(w, "home_improved.gohtml", data); err != nil {
		return fmt.Errorf("execute home template: %w", err)
	}
	return nil
}

// RenderRecipes executes the recipe list template into w.
func (r *Renderer) RenderRecipes(w io.Writer, data RecipesPageData) error {
	if err := r.page.ExecuteTemplate(w, "recipes_list.gohtml", data); err != nil {
		return fmt.Errorf("execute recipes template: %w", err)
	}
	return nil
}
