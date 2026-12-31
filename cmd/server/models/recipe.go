package models

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

var ErrRecipeNotFound = errors.New("recipe not found")

// Recipe contains the fields displayed in the recipe list.
type Recipe struct {
	ID              int64
	Title           string
	Description     string
	Servings        int
	PrepTimeMinutes int
	CookTimeMinutes int
}

// RecipeIngredient contains one ingredient line for a recipe.
type RecipeIngredient struct {
	IngredientID    int64
	UnitID          int64
	Name            string
	Quantity        string
	UnitName        string
	PreparationNote string
}

// IngredientOption contains an ingredient selectable in the recipe editor.
type IngredientOption struct {
	ID   int64
	Name string
}

// UnitOption contains a unit selectable in the recipe editor.
type UnitOption struct {
	ID   int64
	Name string
}

// RecipeInstruction contains one ordered cooking instruction.
type RecipeInstruction struct {
	StepNumber      int
	Instruction     string
	DurationMinutes int
}

// RecipeComment contains a comment and its display author and timestamp.
type RecipeComment struct {
	AuthorName string
	Body       string
	CreatedAt  time.Time
}

// RecipeDetails contains a recipe and all data displayed on its detail page.
type RecipeDetails struct {
	Recipe
	Ingredients  []RecipeIngredient
	Instructions []RecipeInstruction
	Comments     []RecipeComment
}

// RecipeEditorData contains a recipe and the choices needed by its edit form.
type RecipeEditorData struct {
	Details              RecipeDetails
	AvailableIngredients []IngredientOption
	Units                []UnitOption
}

// RecipeUpdate contains the editable recipe fields and replacement rows.
type RecipeUpdate struct {
	Title           string
	Description     string
	Servings        int
	PrepTimeMinutes int
	CookTimeMinutes int
	Ingredients     []RecipeIngredientUpdate
	Instructions    []RecipeInstructionUpdate
}

// RecipeIngredientUpdate contains one ingredient row submitted by the editor.
type RecipeIngredientUpdate struct {
	IngredientID    int64
	UnitID          int64
	Quantity        string
	PreparationNote string
}

// RecipeInstructionUpdate contains one instruction row submitted by the editor.
type RecipeInstructionUpdate struct {
	Instruction     string
	DurationMinutes int
}

// RecipeStore provides read and write access to stored recipes.
type RecipeStore interface {
	ListRecipes(context.Context) ([]Recipe, error)
	RecipeByID(context.Context, int64) (RecipeDetails, error)
	RecipeOptions(context.Context) (RecipeEditorData, error)
	RecipeEditor(context.Context, int64) (RecipeEditorData, error)
	CreateRecipe(context.Context, RecipeUpdate) (int64, error)
	UpdateRecipe(context.Context, int64, RecipeUpdate) error
	DeleteRecipe(context.Context, int64) error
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
		        COALESCE(servings, 0), COALESCE(prep_time_minutes, 0),
		        COALESCE(cook_time_minutes, 0)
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
			&recipe.Servings,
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

// RecipeByID returns a recipe with its ingredients, steps, and comments.
func (s *MySQLRecipeStore) RecipeByID(ctx context.Context, id int64) (RecipeDetails, error) {
	var details RecipeDetails
	err := s.db.QueryRowContext(ctx,
		`SELECT id, title, COALESCE(description, ''),
		        COALESCE(servings, 0), COALESCE(prep_time_minutes, 0),
		        COALESCE(cook_time_minutes, 0)
		 FROM recipes WHERE id = ?`,
		id,
	).Scan(
		&details.ID,
		&details.Title,
		&details.Description,
		&details.Servings,
		&details.PrepTimeMinutes,
		&details.CookTimeMinutes,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return RecipeDetails{}, fmt.Errorf("find recipe %d: %w", id, ErrRecipeNotFound)
	}
	if err != nil {
		return RecipeDetails{}, fmt.Errorf("find recipe %d: %w", id, err)
	}

	details.Ingredients, err = s.ingredientsForRecipe(ctx, id)
	if err != nil {
		return RecipeDetails{}, err
	}
	details.Instructions, err = s.instructionsForRecipe(ctx, id)
	if err != nil {
		return RecipeDetails{}, err
	}
	details.Comments, err = s.commentsForRecipe(ctx, id)
	if err != nil {
		return RecipeDetails{}, err
	}
	return details, nil
}

// RecipeEditor loads a recipe and the ingredient and unit choices for its form.
func (s *MySQLRecipeStore) RecipeEditor(ctx context.Context, id int64) (RecipeEditorData, error) {
	details, err := s.RecipeByID(ctx, id)
	if err != nil {
		return RecipeEditorData{}, err
	}
	editor, err := s.RecipeOptions(ctx)
	if err != nil {
		return RecipeEditorData{}, err
	}
	editor.Details = details
	return editor, nil
}

// RecipeOptions loads the selectable ingredients and units for a recipe form.
func (s *MySQLRecipeStore) RecipeOptions(ctx context.Context) (RecipeEditorData, error) {
	ingredients, err := s.availableIngredients(ctx)
	if err != nil {
		return RecipeEditorData{}, err
	}
	units, err := s.availableUnits(ctx)
	if err != nil {
		return RecipeEditorData{}, err
	}
	return RecipeEditorData{
		AvailableIngredients: ingredients,
		Units:                units,
	}, nil
}

// CreateRecipe inserts a recipe and its ingredients and steps atomically.
func (s *MySQLRecipeStore) CreateRecipe(ctx context.Context, update RecipeUpdate) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("begin create recipe: %w", err)
	}
	defer tx.Rollback()

	description, servings, prepTime, cookTime := recipeDatabaseValues(update)
	result, err := tx.ExecContext(ctx,
		`INSERT INTO recipes (title, description, servings, prep_time_minutes, cook_time_minutes)
		 VALUES (?, ?, ?, ?, ?)`,
		update.Title, description, servings, prepTime, cookTime,
	)
	if err != nil {
		return 0, fmt.Errorf("insert recipe: %w", err)
	}
	recipeID, err := result.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("get new recipe ID: %w", err)
	}
	if err := insertRecipeComponents(ctx, tx, recipeID, update); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit new recipe: %w", err)
	}
	return recipeID, nil
}

// UpdateRecipe atomically replaces a recipe's editable data, ingredients, and steps.
func (s *MySQLRecipeStore) UpdateRecipe(ctx context.Context, id int64, update RecipeUpdate) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin update recipe %d: %w", id, err)
	}
	defer tx.Rollback()

	var existingID int64
	err = tx.QueryRowContext(ctx, `SELECT id FROM recipes WHERE id = ? FOR UPDATE`, id).Scan(&existingID)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("find recipe %d: %w", id, ErrRecipeNotFound)
	}
	if err != nil {
		return fmt.Errorf("lock recipe %d: %w", id, err)
	}

	description, servings, prepTime, cookTime := recipeDatabaseValues(update)
	if _, err := tx.ExecContext(ctx,
		`UPDATE recipes
		 SET title = ?, description = ?, servings = ?,
		     prep_time_minutes = ?, cook_time_minutes = ?
		 WHERE id = ?`,
		update.Title, description, servings, prepTime, cookTime, id,
	); err != nil {
		return fmt.Errorf("update recipe %d: %w", id, err)
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM recipe_ingredients WHERE recipe_id = ?`, id); err != nil {
		return fmt.Errorf("replace ingredients for recipe %d: %w", id, err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM recipe_steps WHERE recipe_id = ?`, id); err != nil {
		return fmt.Errorf("replace instructions for recipe %d: %w", id, err)
	}
	if err := insertRecipeComponents(ctx, tx, id, update); err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit recipe %d update: %w", id, err)
	}
	return nil
}

// DeleteRecipe removes a recipe and its dependent rows from MySQL.
func (s *MySQLRecipeStore) DeleteRecipe(ctx context.Context, id int64) error {
	result, err := s.db.ExecContext(ctx, `DELETE FROM recipes WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete recipe %d: %w", id, err)
	}
	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("check deleted recipe %d: %w", id, err)
	}
	if rowsAffected == 0 {
		return fmt.Errorf("delete recipe %d: %w", id, ErrRecipeNotFound)
	}
	return nil
}

func recipeDatabaseValues(update RecipeUpdate) (description, servings, prepTime, cookTime any) {
	if update.Description != "" {
		description = update.Description
	}
	if update.Servings > 0 {
		servings = update.Servings
	}
	if update.PrepTimeMinutes > 0 {
		prepTime = update.PrepTimeMinutes
	}
	if update.CookTimeMinutes > 0 {
		cookTime = update.CookTimeMinutes
	}
	return description, servings, prepTime, cookTime
}

func insertRecipeComponents(ctx context.Context, tx *sql.Tx, recipeID int64, update RecipeUpdate) error {
	for index, ingredient := range update.Ingredients {
		var quantity, unitID, preparationNote any
		if ingredient.Quantity != "" {
			quantity = ingredient.Quantity
		}
		if ingredient.UnitID > 0 {
			unitID = ingredient.UnitID
		}
		if ingredient.PreparationNote != "" {
			preparationNote = ingredient.PreparationNote
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO recipe_ingredients
			 (recipe_id, ingredient_id, unit_id, quantity, preparation_note, sort_order)
			 VALUES (?, ?, ?, ?, ?, ?)`,
			recipeID, ingredient.IngredientID, unitID, quantity, preparationNote, index+1,
		); err != nil {
			return fmt.Errorf("save ingredient %d for recipe %d: %w", index+1, recipeID, err)
		}
	}

	for index, instruction := range update.Instructions {
		var duration any
		if instruction.DurationMinutes > 0 {
			duration = instruction.DurationMinutes
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO recipe_steps (recipe_id, step_number, instruction, duration_minutes)
			 VALUES (?, ?, ?, ?)`,
			recipeID, index+1, instruction.Instruction, duration,
		); err != nil {
			return fmt.Errorf("save instruction %d for recipe %d: %w", index+1, recipeID, err)
		}
	}
	return nil
}

func (s *MySQLRecipeStore) ingredientsForRecipe(ctx context.Context, recipeID int64) ([]RecipeIngredient, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT ri.ingredient_id, COALESCE(ri.unit_id, 0), i.name,
		        CASE WHEN ri.quantity IS NULL OR ri.quantity = 0 THEN ''
		             ELSE CAST(ri.quantity AS CHAR) END,
		        COALESCE(u.name, ''), COALESCE(ri.preparation_note, '')
		 FROM recipe_ingredients AS ri
		 JOIN ingredients AS i ON i.id = ri.ingredient_id
		 LEFT JOIN units AS u ON u.id = ri.unit_id
		 WHERE ri.recipe_id = ? AND i.name <> ''
		 ORDER BY ri.sort_order, ri.id`,
		recipeID,
	)
	if err != nil {
		return nil, fmt.Errorf("query ingredients for recipe %d: %w", recipeID, err)
	}
	defer rows.Close()

	ingredients := make([]RecipeIngredient, 0)
	for rows.Next() {
		var ingredient RecipeIngredient
		if err := rows.Scan(
			&ingredient.IngredientID,
			&ingredient.UnitID,
			&ingredient.Name,
			&ingredient.Quantity,
			&ingredient.UnitName,
			&ingredient.PreparationNote,
		); err != nil {
			return nil, fmt.Errorf("scan ingredient for recipe %d: %w", recipeID, err)
		}
		ingredient.Quantity = formatQuantity(ingredient.Quantity)
		ingredients = append(ingredients, ingredient)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate ingredients for recipe %d: %w", recipeID, err)
	}
	return ingredients, nil
}

func (s *MySQLRecipeStore) availableIngredients(ctx context.Context) ([]IngredientOption, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, name FROM ingredients WHERE name <> '' ORDER BY name, id`,
	)
	if err != nil {
		return nil, fmt.Errorf("query available ingredients: %w", err)
	}
	defer rows.Close()

	ingredients := make([]IngredientOption, 0)
	for rows.Next() {
		var ingredient IngredientOption
		if err := rows.Scan(&ingredient.ID, &ingredient.Name); err != nil {
			return nil, fmt.Errorf("scan available ingredient: %w", err)
		}
		ingredients = append(ingredients, ingredient)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate available ingredients: %w", err)
	}
	return ingredients, nil
}

func (s *MySQLRecipeStore) availableUnits(ctx context.Context) ([]UnitOption, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name FROM units WHERE name <> '' ORDER BY name, id`)
	if err != nil {
		return nil, fmt.Errorf("query available units: %w", err)
	}
	defer rows.Close()

	units := make([]UnitOption, 0)
	for rows.Next() {
		var unit UnitOption
		if err := rows.Scan(&unit.ID, &unit.Name); err != nil {
			return nil, fmt.Errorf("scan available unit: %w", err)
		}
		units = append(units, unit)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate available units: %w", err)
	}
	return units, nil
}

func (s *MySQLRecipeStore) instructionsForRecipe(ctx context.Context, recipeID int64) ([]RecipeInstruction, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT step_number, instruction, COALESCE(duration_minutes, 0)
		 FROM recipe_steps
		 WHERE recipe_id = ?
		 ORDER BY step_number`,
		recipeID,
	)
	if err != nil {
		return nil, fmt.Errorf("query instructions for recipe %d: %w", recipeID, err)
	}
	defer rows.Close()

	instructions := make([]RecipeInstruction, 0)
	for rows.Next() {
		var instruction RecipeInstruction
		if err := rows.Scan(
			&instruction.StepNumber,
			&instruction.Instruction,
			&instruction.DurationMinutes,
		); err != nil {
			return nil, fmt.Errorf("scan instruction for recipe %d: %w", recipeID, err)
		}
		instructions = append(instructions, instruction)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate instructions for recipe %d: %w", recipeID, err)
	}
	return instructions, nil
}

func (s *MySQLRecipeStore) commentsForRecipe(ctx context.Context, recipeID int64) ([]RecipeComment, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT author_name, body, created_at
		 FROM recipe_comments
		 WHERE recipe_id = ?
		 ORDER BY created_at, id`,
		recipeID,
	)
	if err != nil {
		return nil, fmt.Errorf("query comments for recipe %d: %w", recipeID, err)
	}
	defer rows.Close()

	comments := make([]RecipeComment, 0)
	for rows.Next() {
		var comment RecipeComment
		if err := rows.Scan(&comment.AuthorName, &comment.Body, &comment.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan comment for recipe %d: %w", recipeID, err)
		}
		comments = append(comments, comment)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate comments for recipe %d: %w", recipeID, err)
	}
	return comments, nil
}

func formatQuantity(quantity string) string {
	if strings.Contains(quantity, ".") {
		quantity = strings.TrimRight(quantity, "0")
		quantity = strings.TrimSuffix(quantity, ".")
	}
	return quantity
}
