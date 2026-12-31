package controllers

import (
	"crypto/subtle"
	"errors"
	"log/slog"
	"net/http"

	"aikisoft/recipe/cmd/server/models"
)

func (h *authHandler) recipeDelete(w http.ResponseWriter, r *http.Request) {
	session, ok := h.authenticatedSession(w, r)
	if !ok {
		return
	}
	recipeID, ok := recipeIDFromRequest(w, r)
	if !ok {
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxFormSize)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form submission", http.StatusBadRequest)
		return
	}
	if subtle.ConstantTimeCompare([]byte(session.CSRFToken), []byte(r.PostForm.Get("csrf_token"))) != 1 {
		http.Error(w, "invalid CSRF token", http.StatusForbidden)
		return
	}

	if err := h.recipes.DeleteRecipe(r.Context(), recipeID); errors.Is(err, models.ErrRecipeNotFound) {
		http.NotFound(w, r)
		return
	} else if err != nil {
		slog.Error("delete recipe", "recipe_id", recipeID, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/recipes", http.StatusSeeOther)
}
