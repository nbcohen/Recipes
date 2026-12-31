package controllers

import (
	"crypto/subtle"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"aikisoft/recipe/cmd/server/models"
	"aikisoft/recipe/cmd/server/views"

	"github.com/go-chi/chi/v5"
)

const (
	recipeEditFormSize = 128 << 10
	maxRecipeRows      = 100
)

func (h *authHandler) recipeEdit(w http.ResponseWriter, r *http.Request) {
	session, ok := h.authenticatedSession(w, r)
	if !ok {
		return
	}
	recipeID, ok := recipeIDFromRequest(w, r)
	if !ok {
		return
	}
	editor, ok := h.loadRecipeEditor(w, r, recipeID)
	if !ok {
		return
	}
	h.renderRecipeEdit(w, session, editor, recipeEditFormFromData(editor), false, http.StatusOK, nil)
}

func (h *authHandler) recipeEditSave(w http.ResponseWriter, r *http.Request) {
	session, ok := h.authenticatedSession(w, r)
	if !ok {
		return
	}
	recipeID, ok := recipeIDFromRequest(w, r)
	if !ok {
		return
	}
	editor, ok := h.loadRecipeEditor(w, r, recipeID)
	if !ok {
		return
	}

	initialForm := recipeEditFormFromData(editor)
	form, update, ok := h.readRecipeUpdate(w, r, session, editor, initialForm, false)
	if !ok {
		return
	}
	if err := h.recipes.UpdateRecipe(r.Context(), recipeID, update); errors.Is(err, models.ErrRecipeNotFound) {
		http.NotFound(w, r)
		return
	} else if err != nil {
		slog.Error("save recipe changes", "recipe_id", recipeID, "error", err)
		h.renderRecipeEdit(w, session, editor, form, false, http.StatusInternalServerError, []string{"Unable to save this recipe right now."})
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/recipes/%d", recipeID), http.StatusSeeOther)
}

func (h *authHandler) recipeCreateForm(w http.ResponseWriter, r *http.Request) {
	session, ok := h.authenticatedSession(w, r)
	if !ok {
		return
	}
	editor, ok := h.loadRecipeOptions(w, r)
	if !ok {
		return
	}
	h.renderRecipeEdit(w, session, editor, emptyRecipeEditForm(), true, http.StatusOK, nil)
}

func (h *authHandler) recipeCreate(w http.ResponseWriter, r *http.Request) {
	session, ok := h.authenticatedSession(w, r)
	if !ok {
		return
	}
	editor, ok := h.loadRecipeOptions(w, r)
	if !ok {
		return
	}
	initialForm := emptyRecipeEditForm()
	form, update, ok := h.readRecipeUpdate(w, r, session, editor, initialForm, true)
	if !ok {
		return
	}
	recipeID, err := h.recipes.CreateRecipe(r.Context(), update)
	if err != nil {
		slog.Error("create recipe", "error", err)
		h.renderRecipeEdit(w, session, editor, form, true, http.StatusInternalServerError, []string{"Unable to create this recipe right now."})
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/recipes/%d", recipeID), http.StatusSeeOther)
}

func (h *authHandler) readRecipeUpdate(
	w http.ResponseWriter,
	r *http.Request,
	session authSession,
	editor models.RecipeEditorData,
	initialForm views.RecipeEditForm,
	isNew bool,
) (views.RecipeEditForm, models.RecipeUpdate, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, recipeEditFormSize)
	if err := r.ParseForm(); err != nil {
		h.renderRecipeEdit(w, session, editor, initialForm, isNew, http.StatusBadRequest, []string{"Invalid or oversized form submission."})
		return views.RecipeEditForm{}, models.RecipeUpdate{}, false
	}
	if subtle.ConstantTimeCompare([]byte(session.CSRFToken), []byte(r.PostForm.Get("csrf_token"))) != 1 {
		h.renderRecipeEdit(w, session, editor, initialForm, isNew, http.StatusForbidden, []string{"Your session expired. Please try again."})
		return views.RecipeEditForm{}, models.RecipeUpdate{}, false
	}

	form, formErrors := parseRecipeEditForm(r.PostForm)
	update, validationErrors := validateRecipeEditForm(form, editor)
	formErrors = append(formErrors, validationErrors...)
	if len(formErrors) != 0 {
		h.renderRecipeEdit(w, session, editor, form, isNew, http.StatusBadRequest, formErrors)
		return views.RecipeEditForm{}, models.RecipeUpdate{}, false
	}
	return form, update, true
}

func (h *authHandler) authenticatedSession(w http.ResponseWriter, r *http.Request) (authSession, bool) {
	_, session, err := h.sessionForRequest(w, r)
	if err != nil {
		slog.Error("load visitor session", "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return authSession{}, false
	}
	if session.Account == nil {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return authSession{}, false
	}
	return session, true
}

func recipeIDFromRequest(w http.ResponseWriter, r *http.Request) (int64, bool) {
	recipeID, err := strconv.ParseInt(chi.URLParam(r, "recipeID"), 10, 64)
	if err != nil || recipeID <= 0 {
		http.NotFound(w, r)
		return 0, false
	}
	return recipeID, true
}

func (h *authHandler) loadRecipeEditor(w http.ResponseWriter, r *http.Request, recipeID int64) (models.RecipeEditorData, bool) {
	editor, err := h.recipes.RecipeEditor(r.Context(), recipeID)
	if errors.Is(err, models.ErrRecipeNotFound) {
		http.NotFound(w, r)
		return models.RecipeEditorData{}, false
	}
	if err != nil {
		slog.Error("load recipe editor", "recipe_id", recipeID, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return models.RecipeEditorData{}, false
	}
	return editor, true
}

func (h *authHandler) loadRecipeOptions(w http.ResponseWriter, r *http.Request) (models.RecipeEditorData, bool) {
	editor, err := h.recipes.RecipeOptions(r.Context())
	if err != nil {
		slog.Error("load recipe form options", "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return models.RecipeEditorData{}, false
	}
	return editor, true
}

func (h *authHandler) renderRecipeEdit(
	w http.ResponseWriter,
	session authSession,
	editor models.RecipeEditorData,
	form views.RecipeEditForm,
	isNew bool,
	status int,
	errors []string,
) {
	data := views.RecipeEditPageData{
		PageData: pageDataForSession(session, errors),
		Editor:   editor,
		Form:     form,
		IsNew:    isNew,
	}
	var body strings.Builder
	if err := h.renderer.RenderRecipeEdit(&body, data); err != nil {
		slog.Error("render recipe editor", "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	writeHTMLResponse(w, []byte(body.String()), status)
}

func emptyRecipeEditForm() views.RecipeEditForm {
	return views.RecipeEditForm{
		Ingredients:  []views.RecipeIngredientForm{{}},
		Instructions: []views.RecipeInstructionForm{{}},
	}
}

func recipeEditFormFromData(editor models.RecipeEditorData) views.RecipeEditForm {
	recipe := editor.Details.Recipe
	form := views.RecipeEditForm{
		Title:           recipe.Title,
		Description:     recipe.Description,
		Servings:        formatOptionalInt(recipe.Servings),
		PrepTimeMinutes: formatOptionalInt(recipe.PrepTimeMinutes),
		CookTimeMinutes: formatOptionalInt(recipe.CookTimeMinutes),
	}
	for _, ingredient := range editor.Details.Ingredients {
		form.Ingredients = append(form.Ingredients, views.RecipeIngredientForm{
			IngredientID:    strconv.FormatInt(ingredient.IngredientID, 10),
			UnitID:          strconv.FormatInt(ingredient.UnitID, 10),
			Quantity:        ingredient.Quantity,
			PreparationNote: ingredient.PreparationNote,
		})
	}
	if len(form.Ingredients) == 0 {
		form.Ingredients = append(form.Ingredients, views.RecipeIngredientForm{})
	}
	for _, instruction := range editor.Details.Instructions {
		form.Instructions = append(form.Instructions, views.RecipeInstructionForm{
			Instruction:     instruction.Instruction,
			DurationMinutes: formatOptionalInt(instruction.DurationMinutes),
		})
	}
	if len(form.Instructions) == 0 {
		form.Instructions = append(form.Instructions, views.RecipeInstructionForm{})
	}
	return form
}

func formatOptionalInt(value int) string {
	if value == 0 {
		return ""
	}
	return strconv.Itoa(value)
}

func parseRecipeEditForm(values url.Values) (views.RecipeEditForm, []string) {
	form := views.RecipeEditForm{
		Title:           values.Get("title"),
		Description:     values.Get("description"),
		Servings:        values.Get("servings"),
		PrepTimeMinutes: values.Get("prep_time_minutes"),
		CookTimeMinutes: values.Get("cook_time_minutes"),
	}
	ingredientFields := [][]string{
		values["ingredient_id"],
		values["ingredient_quantity"],
		values["unit_id"],
		values["preparation_note"],
	}
	instructionFields := [][]string{
		values["instruction"],
		values["duration_minutes"],
	}
	var errors []string
	ingredientCount := longestField(ingredientFields)
	instructionCount := longestField(instructionFields)
	if ingredientCount > maxRecipeRows || instructionCount > maxRecipeRows {
		errors = append(errors, "A recipe can contain no more than 100 ingredient rows or instructions.")
	}
	if !sameFieldLengths(ingredientFields) || !sameFieldLengths(instructionFields) {
		errors = append(errors, "The ingredient or instruction rows are incomplete. Please try again.")
	}
	for i := 0; i < min(ingredientCount, maxRecipeRows); i++ {
		form.Ingredients = append(form.Ingredients, views.RecipeIngredientForm{
			IngredientID:    fieldAt(ingredientFields[0], i),
			Quantity:        fieldAt(ingredientFields[1], i),
			UnitID:          fieldAt(ingredientFields[2], i),
			PreparationNote: fieldAt(ingredientFields[3], i),
		})
	}
	for i := 0; i < min(instructionCount, maxRecipeRows); i++ {
		form.Instructions = append(form.Instructions, views.RecipeInstructionForm{
			Instruction:     fieldAt(instructionFields[0], i),
			DurationMinutes: fieldAt(instructionFields[1], i),
		})
	}
	if len(form.Ingredients) == 0 {
		form.Ingredients = append(form.Ingredients, views.RecipeIngredientForm{})
	}
	if len(form.Instructions) == 0 {
		form.Instructions = append(form.Instructions, views.RecipeInstructionForm{})
	}
	return form, errors
}

func fieldAt(values []string, index int) string {
	if index >= len(values) {
		return ""
	}
	return values[index]
}

func longestField(fields [][]string) int {
	longest := 0
	for _, values := range fields {
		if len(values) > longest {
			longest = len(values)
		}
	}
	return longest
}

func sameFieldLengths(fields [][]string) bool {
	if len(fields) < 2 {
		return true
	}
	length := len(fields[0])
	for _, values := range fields[1:] {
		if len(values) != length {
			return false
		}
	}
	return true
}

func validateRecipeEditForm(form views.RecipeEditForm, editor models.RecipeEditorData) (models.RecipeUpdate, []string) {
	update := models.RecipeUpdate{
		Title:       strings.TrimSpace(form.Title),
		Description: strings.TrimSpace(form.Description),
	}
	var errors []string
	if update.Title == "" || !utf8.ValidString(update.Title) || utf8.RuneCountInString(update.Title) > 200 {
		errors = append(errors, "Recipe name is required and must be no more than 200 characters.")
	}
	if !utf8.ValidString(update.Description) || len(update.Description) > 65535 {
		errors = append(errors, "Description must be valid text no larger than 65,535 bytes.")
	}
	update.Servings = parseSmallIntField("Servings", form.Servings, &errors)
	update.PrepTimeMinutes = parseSmallIntField("Prep time", form.PrepTimeMinutes, &errors)
	update.CookTimeMinutes = parseSmallIntField("Cook time", form.CookTimeMinutes, &errors)

	availableIngredients := make(map[int64]struct{}, len(editor.AvailableIngredients))
	for _, ingredient := range editor.AvailableIngredients {
		availableIngredients[ingredient.ID] = struct{}{}
	}
	availableUnits := make(map[int64]struct{}, len(editor.Units))
	for _, unit := range editor.Units {
		availableUnits[unit.ID] = struct{}{}
	}

	for index, ingredient := range form.Ingredients {
		ingredientIDText := strings.TrimSpace(ingredient.IngredientID)
		quantity := strings.TrimSpace(ingredient.Quantity)
		unitIDText := strings.TrimSpace(ingredient.UnitID)
		note := strings.TrimSpace(ingredient.PreparationNote)
		if ingredientIDText == "" && quantity == "" && unitIDText == "" && note == "" {
			continue
		}
		if ingredientIDText == "" {
			errors = append(errors, fmt.Sprintf("Ingredient row %d must have an ingredient selected.", index+1))
			continue
		}
		ingredientID, err := strconv.ParseInt(ingredientIDText, 10, 64)
		if err != nil || ingredientID <= 0 {
			errors = append(errors, fmt.Sprintf("Ingredient row %d has an invalid selection.", index+1))
			continue
		}
		if _, ok := availableIngredients[ingredientID]; !ok {
			errors = append(errors, fmt.Sprintf("Ingredient row %d is not an available ingredient.", index+1))
			continue
		}
		if !validRecipeQuantity(quantity) {
			errors = append(errors, fmt.Sprintf("Ingredient row %d quantity must be a nonnegative number with at most three decimal places.", index+1))
			continue
		}
		if !utf8.ValidString(note) || utf8.RuneCountInString(note) > 255 {
			errors = append(errors, fmt.Sprintf("Ingredient row %d preparation note must be no more than 255 characters.", index+1))
			continue
		}
		var unitID int64
		if unitIDText != "" {
			unitID, err = strconv.ParseInt(unitIDText, 10, 64)
			if err != nil || unitID <= 0 {
				errors = append(errors, fmt.Sprintf("Ingredient row %d has an invalid unit.", index+1))
				continue
			}
			if _, ok := availableUnits[unitID]; !ok {
				errors = append(errors, fmt.Sprintf("Ingredient row %d has an unavailable unit.", index+1))
				continue
			}
		}
		update.Ingredients = append(update.Ingredients, models.RecipeIngredientUpdate{
			IngredientID:    ingredientID,
			UnitID:          unitID,
			Quantity:        quantity,
			PreparationNote: note,
		})
	}

	for index, instruction := range form.Instructions {
		text := strings.TrimSpace(instruction.Instruction)
		durationText := strings.TrimSpace(instruction.DurationMinutes)
		if text == "" && durationText == "" {
			continue
		}
		if text == "" {
			errors = append(errors, fmt.Sprintf("Instruction row %d must include instruction text.", index+1))
			continue
		}
		if !utf8.ValidString(text) || len(text) > 65535 {
			errors = append(errors, fmt.Sprintf("Instruction row %d must be valid text no larger than 65,535 bytes.", index+1))
			continue
		}
		duration := parseSmallIntField(fmt.Sprintf("Instruction row %d duration", index+1), durationText, &errors)
		update.Instructions = append(update.Instructions, models.RecipeInstructionUpdate{
			Instruction:     text,
			DurationMinutes: duration,
		})
	}
	return update, errors
}

func parseSmallIntField(name, value string, errors *[]string) int {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0
	}
	parsed, err := strconv.ParseUint(value, 10, 16)
	if err != nil {
		*errors = append(*errors, name+" must be a whole number between 0 and 65,535.")
		return 0
	}
	return int(parsed)
}

func validRecipeQuantity(quantity string) bool {
	if quantity == "" {
		return true
	}
	parts := strings.Split(quantity, ".")
	if len(parts) > 2 {
		return false
	}
	whole := parts[0]
	if whole == "" {
		whole = "0"
	}
	if len(whole) > 9 || !allDigits(whole) {
		return false
	}
	if len(parts) == 2 && (len(parts[1]) == 0 || len(parts[1]) > 3 || !allDigits(parts[1])) {
		return false
	}
	return true
}

func allDigits(value string) bool {
	if value == "" {
		return false
	}
	for _, char := range value {
		if char < '0' || char > '9' {
			return false
		}
	}
	return true
}
