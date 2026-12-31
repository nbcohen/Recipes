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

// RecipeDetailsPageData provides the common page state and selected recipe to the view.
type RecipeDetailsPageData struct {
	PageData
	Details models.RecipeDetails
}

// RecipeEditForm contains the string values used to render submitted form data.
type RecipeEditForm struct {
	Title           string
	Description     string
	Servings        string
	PrepTimeMinutes string
	CookTimeMinutes string
	Ingredients     []RecipeIngredientForm
	Instructions    []RecipeInstructionForm
}

// RecipeIngredientForm contains one ingredient row in the recipe editor.
type RecipeIngredientForm struct {
	IngredientID    string
	UnitID          string
	Quantity        string
	PreparationNote string
}

// RecipeInstructionForm contains one instruction row in the recipe editor.
type RecipeInstructionForm struct {
	Instruction     string
	DurationMinutes string
}

// RecipeEditPageData contains the recipe editor state and available choices.
type RecipeEditPageData struct {
	PageData
	Editor models.RecipeEditorData
	Form   RecipeEditForm
	IsNew  bool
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
		"recipe_detail.gohtml",
		"recipe_edit.gohtml",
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

// RenderRecipeDetails executes the selected recipe template into w.
func (r *Renderer) RenderRecipeDetails(w io.Writer, data RecipeDetailsPageData) error {
	if err := r.page.ExecuteTemplate(w, "recipe_detail.gohtml", data); err != nil {
		return fmt.Errorf("execute recipe detail template: %w", err)
	}
	return nil
}

// RenderRecipeEdit executes the recipe editor template into w.
func (r *Renderer) RenderRecipeEdit(w io.Writer, data RecipeEditPageData) error {
	if err := r.page.ExecuteTemplate(w, "recipe_edit.gohtml", data); err != nil {
		return fmt.Errorf("execute recipe editor template: %w", err)
	}
	return nil
}
