package models

import (
	"context"
	"database/sql"
	"fmt"
)

// Recipe contains the fields displayed in the recipe list.
type Recipe struct {
	ID              int64
	Title           string
	Description     string
	PrepTimeMinutes int
	CookTimeMinutes int
}

// RecipeStore provides read access to stored recipes.
type RecipeStore interface {
	ListRecipes(context.Context) ([]Recipe, error)
}

// MySQLRecipeStore loads recipes from MySQL.
type MySQLRecipeStore struct {
	db *sql.DB
}

// NewMySQLRecipeStore creates a recipe store backed by db.
func NewMySQLRecipeStore(db *sql.DB) *MySQLRecipeStore {
	return &MySQLRecipeStore{db: db}
}

// ListRecipes returns recipes ordered by title and ID.
func (s *MySQLRecipeStore) ListRecipes(ctx context.Context) ([]Recipe, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, title, COALESCE(description, ''),
		        COALESCE(prep_time_minutes, 0), COALESCE(cook_time_minutes, 0)
		 FROM recipes
		 ORDER BY title, id`,
	)
	if err != nil {
		return nil, fmt.Errorf("query recipes: %w", err)
	}
	defer rows.Close()

	recipes := make([]Recipe, 0)
	for rows.Next() {
		var recipe Recipe
		if err := rows.Scan(
			&recipe.ID,
			&recipe.Title,
			&recipe.Description,
			&recipe.PrepTimeMinutes,
			&recipe.CookTimeMinutes,
		); err != nil {
			return nil, fmt.Errorf("scan recipe: %w", err)
		}
		recipes = append(recipes, recipe)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate recipes: %w", err)
	}
	return recipes, nil
}
