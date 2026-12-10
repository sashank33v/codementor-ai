package auth

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Preferences struct {
	PreferredLanguageID   *int32 `json:"preferred_language_id"`
	ExplanationLanguage   string `json:"explanation_language"`
	PreferredDifficulty   string `json:"preferred_difficulty"`
	PreferredPracticeMode string `json:"preferred_practice_mode"`
}

type Language struct {
	ID                int32  `json:"id"`
	Slug              string `json:"slug"`
	Name              string `json:"name"`
	MonacoLanguage    string `json:"monaco_language"`
	ReviewEnabled     bool   `json:"review_enabled"`
	GenerationEnabled bool   `json:"generation_enabled"`
	ExecutionEnabled  bool   `json:"execution_enabled"`
	TestingEnabled    bool   `json:"testing_enabled"`
}

func apiError(c *gin.Context, status int, message string) {
	c.JSON(status, gin.H{"error": message})
}

// Decode a bounded, non-empty JSON object.
func decodePatch(c *gin.Context) (map[string]json.RawMessage, bool) {

	c.Request.Body = http.MaxBytesReader(
		c.Writer, c.Request.Body, 8*1024,
	)

	decoder := json.NewDecoder(c.Request.Body)

	var fields map[string]json.RawMessage

	err := decoder.Decode(&fields)

	if err == nil {
		if trailing := decoder.Decode(new(any)); trailing != io.EOF {
			if trailing == nil {
				err = errors.New("unexpected JSON value")
			} else {
				err = trailing
			}
		}
	}

	var sizeErr *http.MaxBytesError

	if errors.As(err, &sizeErr) {
		apiError(c, 413, "request too large")
		return nil, false
	}

	if err != nil || len(fields) == 0 {
		apiError(c, 400, "invalid or empty request")
		return nil, false
	}

	return fields, true
}

func RegisterUserRoutes(
	router *gin.Engine,
	pool *pgxpool.Pool,
	tokens *TokenManager,
) {

	users := router.Group("/api/v1/users/me")
	users.Use(RequireAuth(pool, tokens))

	users.PATCH("", updateProfile(pool))
	users.GET("/preferences", getPreferences(pool))
	users.PATCH("/preferences", updatePreferences(pool))

	router.GET("/api/v1/languages", listLanguages(pool))
}

func updateProfile(pool *pgxpool.Pool) gin.HandlerFunc {

	return func(c *gin.Context) {

		user, ok := CurrentUser(c)

		if !ok {
			apiError(c, 401, "authentication required")
			return
		}

		fields, ok := decodePatch(c)

		if !ok {
			return
		}

		var name string

		raw, exists := fields["display_name"]

		if len(fields) != 1 || !exists ||
			json.Unmarshal(raw, &name) != nil {

			apiError(c, 400, "only display_name can be updated")
			return
		}

		name = strings.TrimSpace(name)

		if name == "" ||
			utf8.RuneCountInString(name) > 100 ||
			strings.ContainsRune(name, 0) {

			apiError(c, 400, "invalid display name")
			return
		}

		ctx, cancel := context.WithTimeout(
			c.Request.Context(), 5*time.Second,
		)
		defer cancel()

		err := pool.QueryRow(ctx, `
			UPDATE users
			SET display_name = $2,
			    updated_at = NOW()
			WHERE id = $1::uuid
			  AND is_active = TRUE
			RETURNING id::text,
			          display_name,
			          COALESCE(email, ''),
			          created_at
		`, user.ID, name).Scan(
			&user.ID,
			&user.DisplayName,
			&user.Email,
			&user.CreatedAt,
		)

		if errors.Is(err, pgx.ErrNoRows) {
			apiError(c, 404, "user not found")
			return
		}

		if err != nil {
			apiError(c, 500, "profile update failed")
			return
		}

		c.JSON(http.StatusOK, gin.H{"user": user})
	}
}

func scanPreferences(row pgx.Row) (Preferences, error) {

	var result Preferences

	err := row.Scan(
		&result.PreferredLanguageID,
		&result.ExplanationLanguage,
		&result.PreferredDifficulty,
		&result.PreferredPracticeMode,
	)

	return result, err
}

func getPreferences(pool *pgxpool.Pool) gin.HandlerFunc {

	return func(c *gin.Context) {

		user, ok := CurrentUser(c)

		if !ok {
			apiError(c, 401, "authentication required")
			return
		}

		ctx, cancel := context.WithTimeout(
			c.Request.Context(), 5*time.Second,
		)
		defer cancel()

		result, err := scanPreferences(pool.QueryRow(ctx, `
			SELECT preferred_language_id,
			       explanation_language,
			       preferred_difficulty,
			       preferred_practice_mode
			FROM user_preferences
			WHERE user_id = $1::uuid
		`, user.ID))

		if errors.Is(err, pgx.ErrNoRows) {
			apiError(c, 404, "preferences not found")
			return
		}

		if err != nil {
			apiError(c, 500, "preferences lookup failed")
			return
		}

		c.JSON(http.StatusOK, gin.H{"preferences": result})
	}
}

type preferencePatch struct {
	languageSet bool
	languageID  *int32
	explanation *string
	difficulty  *string
	mode        *string
}

func allowedValue(
	raw json.RawMessage,
	allowed ...string,
) (*string, bool) {

	var value string

	if json.Unmarshal(raw, &value) != nil {
		return nil, false
	}

	for _, option := range allowed {
		if value == option {
			return &value, true
		}
	}

	return nil, false
}

func parsePreferencePatch(
	fields map[string]json.RawMessage,
) (preferencePatch, error) {

	var patch preferencePatch

	if len(fields) == 0 {
		return patch, errors.New("empty preferences update")
	}

	for field, raw := range fields {

		var ok bool

		switch field {

		case "preferred_language_id":

			patch.languageSet = true

			if err := json.Unmarshal(raw, &patch.languageID); err != nil {
				return patch, errors.New("invalid language ID")
			}

			if patch.languageID != nil && *patch.languageID <= 0 {
				return patch, errors.New("invalid language ID")
			}

		case "explanation_language":

			patch.explanation, ok = allowedValue(
				raw, "english", "telgish",
			)

			if !ok {
				return patch, errors.New("invalid explanation language")
			}

		case "preferred_difficulty":

			patch.difficulty, ok = allowedValue(
				raw, "easy", "medium", "hard",
			)

			if !ok {
				return patch, errors.New("invalid difficulty")
			}

		case "preferred_practice_mode":

			patch.mode, ok = allowedValue(
				raw, "guided", "strict",
			)

			if !ok {
				return patch, errors.New("invalid practice mode")
			}

		default:
			return patch, errors.New("unknown preference field")
		}
	}

	return patch, nil
}

func updatePreferences(pool *pgxpool.Pool) gin.HandlerFunc {

	return func(c *gin.Context) {

		user, ok := CurrentUser(c)

		if !ok {
			apiError(c, 401, "authentication required")
			return
		}

		fields, ok := decodePatch(c)

		if !ok {
			return
		}

		patch, err := parsePreferencePatch(fields)

		if err != nil {
			apiError(c, 400, err.Error())
			return
		}

		ctx, cancel := context.WithTimeout(
			c.Request.Context(), 5*time.Second,
		)
		defer cancel()

		// Validate the selected programming language.
		if patch.languageID != nil {

			var exists bool

			err = pool.QueryRow(ctx, `
				SELECT EXISTS (
					SELECT 1
					FROM programming_languages
					WHERE id = $1
					  AND is_active = TRUE
				)
			`, *patch.languageID).Scan(&exists)

			if err != nil {
				apiError(c, 500, "language lookup failed")
				return
			}

			if !exists {
				apiError(c, 400, "unsupported programming language")
				return
			}
		}

		// Update only explicitly supplied fields.
		result, err := scanPreferences(pool.QueryRow(ctx, `
			UPDATE user_preferences AS p
			SET preferred_language_id =
			      CASE WHEN $2::boolean
			           THEN $3::integer
			           ELSE p.preferred_language_id
			      END,
			    explanation_language =
			      COALESCE($4::text, p.explanation_language),
			    preferred_difficulty =
			      COALESCE($5::text, p.preferred_difficulty),
			    preferred_practice_mode =
			      COALESCE($6::text, p.preferred_practice_mode),
			    updated_at = NOW()
			WHERE p.user_id = $1::uuid
			  AND EXISTS (
			      SELECT 1 FROM users
			      WHERE id = p.user_id
			        AND is_active = TRUE
			  )
			  AND (
			      NOT $2::boolean
			      OR $3::integer IS NULL
			      OR EXISTS (
			          SELECT 1 FROM programming_languages
			          WHERE id = $3::integer
			            AND is_active = TRUE
			      )
			  )
			RETURNING preferred_language_id,
			          explanation_language,
			          preferred_difficulty,
			          preferred_practice_mode
		`,
			user.ID,
			patch.languageSet,
			patch.languageID,
			patch.explanation,
			patch.difficulty,
			patch.mode,
		))

		if errors.Is(err, pgx.ErrNoRows) {
			apiError(c, 404, "preferences unavailable")
			return
		}

		if err != nil {
			apiError(c, 500, "preferences update failed")
			return
		}

		c.JSON(http.StatusOK, gin.H{"preferences": result})
	}
}

func listLanguages(pool *pgxpool.Pool) gin.HandlerFunc {

	return func(c *gin.Context) {

		ctx, cancel := context.WithTimeout(
			c.Request.Context(), 5*time.Second,
		)
		defer cancel()

		rows, err := pool.Query(ctx, `
			SELECT l.id,
			       l.slug,
			       l.name,
			       l.monaco_language,
			       COALESCE(c.review_enabled, FALSE),
			       COALESCE(c.generation_enabled, FALSE),
			       COALESCE(c.execution_enabled, FALSE),
			       COALESCE(c.testing_enabled, FALSE)
			FROM programming_languages l
			LEFT JOIN language_capabilities c
			       ON c.language_id = l.id
			WHERE l.is_active = TRUE
			ORDER BY l.id
		`)

		if err != nil {
			apiError(c, 500, "language catalog unavailable")
			return
		}

		defer rows.Close()

		languages := make([]Language, 0)

		for rows.Next() {

			var lang Language

			err := rows.Scan(
				&lang.ID,
				&lang.Slug,
				&lang.Name,
				&lang.MonacoLanguage,
				&lang.ReviewEnabled,
				&lang.GenerationEnabled,
				&lang.ExecutionEnabled,
				&lang.TestingEnabled,
			)

			if err != nil {
				apiError(c, 500, "language catalog unavailable")
				return
			}

			languages = append(languages, lang)
		}

		if rows.Err() != nil {
			apiError(c, 500, "language catalog unavailable")
			return
		}

		c.JSON(http.StatusOK, gin.H{
			"languages": languages,
			"total":     len(languages),
		})
	}
}
