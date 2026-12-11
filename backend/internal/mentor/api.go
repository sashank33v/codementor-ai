package mentor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sashank33v/codementor-ai/backend/internal/auth"
	"github.com/sashank33v/codementor-ai/backend/internal/clients/ai"
	"io"
	"log"
	"net/http"
	"time"
)

var errStrict = errors.New("strict practice active")
var errConflict = errors.New("mentor context unavailable or hint limit reached")
var errBudget = errors.New("mentor capacity or budget exceeded")

type Intelligence interface {
	Retrieve(context.Context, ai.RAGQuery) ([]ai.RAGHit, error)
	Generate(context.Context, ai.GenerationRequest) (ai.GenerationResponse, error)
}
type API struct {
	pool  *pgxpool.Pool
	llm   Intelligence
	slots chan struct{}
}

func NewAPI(p *pgxpool.Pool, llm *ai.LLMClient) *API {
	a := &API{pool: p, slots: make(chan struct{}, 1)}
	if llm != nil {
		a.llm = llm
	}
	return a
}
func (a *API) RegisterRoutes(router *gin.Engine, tokens *auth.TokenManager) {
	g := router.Group("/api/v1/mentor", auth.RequireAuth(a.pool, tokens))
	g.POST("/messages", a.create)
	g.GET("/conversations", a.list)
	g.GET("/conversations/:id", a.get)
}
func fail(c *gin.Context, e error) {
	switch {
	case errors.Is(e, errStrict):
		c.JSON(409, gin.H{"error": "mentor disabled during strict practice"})
	case errors.Is(e, errConflict):
		c.JSON(409, gin.H{"error": "mentor context unavailable or hint limit reached"})
	case errors.Is(e, pgx.ErrNoRows):
		c.JSON(404, gin.H{"error": "mentor context not found"})
	case errors.Is(e, errBudget):
		c.JSON(429, gin.H{"error": "mentor capacity or daily budget exhausted"})
	default:
		c.JSON(503, gin.H{"error": "mentor service unavailable"})
	}
}
func lockUser(ctx context.Context, tx pgx.Tx, user string) error {
	_, e := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(741201885,hashtext($1))`, user)
	return e
}
func strictGuard(ctx context.Context, tx pgx.Tx, user string) error {
	var active bool
	e := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM practice_sessions WHERE user_id=$1::text::uuid AND mode='strict' AND status='active' AND (expires_at IS NULL OR expires_at>clock_timestamp()))`, user).Scan(&active)
	if e != nil {
		return e
	}
	if active {
		return errStrict
	}
	return nil
}

type Turn struct {
	ID, Conversation, Public string
	Level                    int
	History                  []Message
}

func (a *API) reserve(ctx context.Context, user string, r Request) (Turn, error) {
	var t Turn
	tx, e := a.pool.Begin(ctx)
	if e != nil {
		return t, e
	}
	defer tx.Rollback(ctx)
	if e = lockUser(ctx, tx, user); e != nil {
		return t, e
	}
	if e = strictGuard(ctx, tx, user); e != nil {
		return t, e
	}
	if _, e = tx.Exec(ctx, `UPDATE mentor_turns SET status='failed',error_code='interrupted',completed_at=clock_timestamp() WHERE user_id=$1::text::uuid AND status='started' AND created_at<clock_timestamp()-interval '3 minutes'`, user); e != nil {
		return t, e
	}
	var count int
	var busy bool
	e = tx.QueryRow(ctx, `SELECT count(*),COALESCE(bool_or(status='started'),false) FROM mentor_turns WHERE user_id=$1::text::uuid AND created_at>clock_timestamp()-interval '24 hours'`, user).Scan(&count, &busy)
	if e != nil {
		return t, e
	}
	if count >= 12 || busy {
		return t, errBudget
	}
	if r.SessionID != "" {
		var lang string
		var hints int
		var mode, status string
		e = tx.QueryRow(ctx, `SELECT l.slug,s.hints_used,s.mode,s.status,left(q.description,3000) FROM practice_sessions s JOIN questions q ON q.id=s.question_id JOIN programming_languages l ON l.id=q.language_id WHERE s.id=$1::text::uuid AND s.user_id=$2::text::uuid AND s.f8_managed AND q.status='validated' AND l.is_active AND (s.expires_at IS NULL OR s.expires_at>clock_timestamp()) FOR UPDATE OF s`, r.SessionID, user).Scan(&lang, &hints, &mode, &status, &t.Public)
		if e != nil {
			return t, e
		}
		if mode != "guided" || status != "active" || hints >= 3 || lang != r.Language {
			return t, errConflict
		}
		t.Level = hints + 1
	}
	if r.ReviewID != "" {
		var lang string
		e = tx.QueryRow(ctx, `SELECT l.slug,left(COALESCE(r.summary,''),3000) FROM code_reviews r JOIN programming_languages l ON l.id=r.language_id WHERE r.id=$1::text::uuid AND r.user_id=$2::text::uuid AND r.status='completed'`, r.ReviewID, user).Scan(&lang, &t.Public)
		if e != nil {
			return t, e
		}
		if lang != r.Language {
			return t, errConflict
		}
	}
	if r.ConversationID != "" {
		var match bool
		e = tx.QueryRow(ctx, `SELECT kind=$3::varchar AND l.slug=$4 AND COALESCE(session_id::text,'')=$5 AND COALESCE(review_id::text,'')=$6 AND explanation_language=$7::varchar FROM mentor_turns t JOIN programming_languages l ON l.id=t.language_id WHERE t.conversation_id=$1::text::uuid AND t.user_id=$2::text::uuid AND t.status='completed' ORDER BY t.created_at DESC LIMIT 1`, r.ConversationID, user, r.Kind, r.Language, r.SessionID, r.ReviewID, r.ExplanationLanguage).Scan(&match)
		if e != nil {
			return t, e
		}
		if !match {
			return t, errConflict
		}
		t.Conversation = r.ConversationID
		rows, e := tx.Query(ctx, `SELECT m.role,left(m.content,1000) FROM mentor_messages m JOIN mentor_turns t ON t.id=m.turn_id WHERE m.user_id=$1::text::uuid AND m.conversation_id=$2::text::uuid AND t.status='completed' ORDER BY t.created_at DESC,t.id DESC,CASE WHEN m.role='assistant' THEN 0 ELSE 1 END LIMIT 4`, user, t.Conversation)
		if e != nil {
			return t, e
		}
		for rows.Next() {
			var m Message
			if e = rows.Scan(&m.Role, &m.Content); e != nil {
				rows.Close()
				return t, e
			}
			t.History = append(t.History, m)
		}
		e = rows.Err()
		rows.Close()
		if e != nil {
			return t, e
		}
		for i, j := 0, len(t.History)-1; i < j; i, j = i+1, j-1 {
			t.History[i], t.History[j] = t.History[j], t.History[i]
		}
	} else {
		if e = tx.QueryRow(ctx, `SELECT gen_random_uuid()::text`).Scan(&t.Conversation); e != nil {
			return t, e
		}
	}
	e = tx.QueryRow(ctx, `INSERT INTO mentor_turns(conversation_id,user_id,language_id,session_id,review_id,kind,explanation_language,hint_level) SELECT $1::text::uuid,$2::text::uuid,id,NULLIF($3::text,'')::uuid,NULLIF($4::text,'')::uuid,$5,$6,NULLIF($7::int,0) FROM programming_languages WHERE slug=$8 AND is_active RETURNING id::text`, t.Conversation, user, r.SessionID, r.ReviewID, r.Kind, r.ExplanationLanguage, t.Level, r.Language).Scan(&t.ID)
	if e != nil {
		return t, e
	}
	if e = tx.Commit(ctx); e != nil {
		return t, e
	}
	return t, nil
}
func (a *API) markFailed(user, id, reason string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, e := a.pool.Exec(ctx, `UPDATE mentor_turns SET status='failed',error_code=$3,completed_at=clock_timestamp() WHERE id=$1::text::uuid AND user_id=$2::text::uuid AND status='started'`, id, user, reason); e != nil {
		log.Print("mentor failure persistence unavailable")
	}
}
func (a *API) finish(ctx context.Context, user string, r Request, t Turn, result ai.GenerationResponse, answer string, hits []ai.RAGHit, ids []int) ([]byte, error) {
	tx, e := a.pool.Begin(ctx)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback(ctx)
	if e = lockUser(ctx, tx, user); e != nil {
		return nil, e
	}
	if e = strictGuard(ctx, tx, user); e != nil {
		return nil, e
	}
	if r.Kind == "hint" {
		tag, e := tx.Exec(ctx, `UPDATE practice_sessions SET hints_used=hints_used+1 WHERE id=$1::text::uuid AND user_id=$2::text::uuid AND f8_managed AND mode='guided' AND status='active' AND hints_used=$3::int-1 AND hints_used<3 AND (expires_at IS NULL OR expires_at>clock_timestamp())`, r.SessionID, user, t.Level)
		if e != nil {
			return nil, e
		}
		if tag.RowsAffected() != 1 {
			return nil, errConflict
		}
	}
	citations := []map[string]any{}
	for _, n := range ids {
		h := hits[n-1]
		var excerpt, url, heading string
		e = tx.QueryRow(ctx, `SELECT k.content,d.document_url,COALESCE(k.heading,'') FROM knowledge_chunks k JOIN knowledge_documents d ON d.id=k.document_id JOIN knowledge_sources s ON s.id=d.source_id JOIN programming_languages l ON l.id=s.language_id WHERE k.id=$1::text::uuid AND k.content=$2 AND l.slug=$3 AND s.ingestion_allowed`, h.ChunkID, h.Content, r.Language).Scan(&excerpt, &url, &heading)
		if e != nil {
			return nil, e
		}
		citations = append(citations, map[string]any{"label": fmt.Sprintf("S%d", n), "chunk_id": h.ChunkID, "excerpt": truncate(excerpt, 1800), "document_url": url, "heading": heading})
	}
	meta, e := json.Marshal(map[string]any{"citations": citations, "provider": result.Provider, "model": result.Model, "usage": result.Usage, "known_total_tokens": result.KnownTotalTokens, "usage_complete": result.UsageComplete, "prompt_version": result.PromptVersion, "citation_validation": "identity_only", "answer_verification": "not_executed"})
	if e != nil {
		return nil, e
	}
	tag, e := tx.Exec(ctx, `UPDATE mentor_turns SET status='completed',completed_at=clock_timestamp(),llm_request_id=$3::text::uuid,metadata=$4::jsonb WHERE id=$1::text::uuid AND user_id=$2::text::uuid AND status='started'`, t.ID, user, result.RequestID, string(meta))
	if e != nil {
		return nil, e
	}
	if tag.RowsAffected() != 1 {
		return nil, errConflict
	}
	in, out := int64(0), int64(0)
	if result.Usage.InputTokens != nil {
		in = *result.Usage.InputTokens
	}
	if result.Usage.OutputTokens != nil {
		out = *result.Usage.OutputTokens
	}
	for _, m := range []Message{{"user", r.Message}, {"assistant", answer}} {
		var model string
		var level int
		var i, o int64
		if m.Role == "assistant" {
			model = result.Model
			level = t.Level
			i = in
			o = out
		}
		_, e = tx.Exec(ctx, `INSERT INTO mentor_messages(user_id,conversation_id,session_id,review_id,role,content,explanation_language,hint_level,ai_model,input_tokens,output_tokens,turn_id) VALUES($1::text::uuid,$2::text::uuid,NULLIF($3::text,'')::uuid,NULLIF($4::text,'')::uuid,$5,$6,$7,NULLIF($8::int,0),NULLIF($9::text,''),$10,$11,$12::text::uuid)`, user, t.Conversation, r.SessionID, r.ReviewID, m.Role, m.Content, r.ExplanationLanguage, level, model, i, o, t.ID)
		if e != nil {
			return nil, e
		}
	}
	body, e := json.Marshal(map[string]any{"turn_id": t.ID, "conversation_id": t.Conversation, "answer": answer, "hint_level": t.Level, "status": "completed", "metadata": json.RawMessage(meta)})
	if e != nil {
		return nil, e
	}
	if e = tx.Commit(ctx); e != nil {
		return nil, e
	}
	return body, nil
}
func (a *API) create(c *gin.Context) {
	u, ok := auth.CurrentUser(c)
	if !ok {
		c.JSON(401, gin.H{"error": "authentication required"})
		return
	}
	if c.ContentType() != "application/json" {
		c.JSON(415, gin.H{"error": "application/json required"})
		return
	}
	raw, e := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 32768))
	if e != nil {
		c.JSON(413, gin.H{"error": "request too large"})
		return
	}
	r, e := decodeRequest(raw)
	if e != nil {
		c.JSON(400, gin.H{"error": "invalid mentor request or missing consent"})
		return
	}
	if a.llm == nil {
		fail(c, errors.New("llm unavailable"))
		return
	}
	select {
	case a.slots <- struct{}{}:
		defer func() { <-a.slots }()
	default:
		fail(c, errBudget)
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 110*time.Second)
	defer cancel()
	t, e := a.reserve(ctx, u.ID, r)
	if e != nil {
		fail(c, e)
		return
	}
	stop := func(code int, reason string) {
		a.markFailed(u.ID, t.ID, reason)
		c.JSON(code, gin.H{"error": reason, "turn_id": t.ID})
	}
	hits, e := a.llm.Retrieve(ctx, ai.RAGQuery{Query: retrievalQuery(r, t.Public), Language: r.Language, K: 3})
	if e != nil {
		stop(503, "retrieval_unavailable")
		return
	}
	evidence := []Evidence{}
	for i, h := range hits {
		evidence = append(evidence, Evidence{fmt.Sprintf("S%d", i+1), h.Content, h.Heading})
	}
	data, e := buildContext(r, t.Level, t.Public, t.History, evidence)
	if e != nil {
		stop(400, "context_budget_exceeded")
		return
	}
	result, e := a.llm.Generate(ctx, ai.GenerationRequest{Task: "mentor_" + r.Kind, UserInput: r.Message, Context: data, ExplanationLanguage: r.ExplanationLanguage, Output: "json", MaxOutputTokens: 1024, UserID: u.ID})
	if e != nil {
		if errors.Is(e, ai.ErrLLMBusy) {
			stop(429, "llm_budget_or_capacity")
		} else {
			stop(503, "llm_unavailable")
		}
		return
	}
	if !uuidRE.MatchString(result.RequestID) || result.Structured == nil {
		stop(502, "invalid_model_response")
		return
	}
	answer := result.Structured.Answer
	ids, e := parseAnswer(answer, len(hits), r.Kind == "hint")
	if e != nil {
		stop(502, "invalid_mentor_answer")
		return
	}
	body, e := a.finish(ctx, u.ID, r, t, result, answer, hits, ids)
	if e != nil {
		a.markFailed(u.ID, t.ID, "mentor_persistence_failed")
		fail(c, e)
		return
	}
	c.Data(201, "application/json", body)
}
func (a *API) history(c *gin.Context, detail bool) {
	u, ok := auth.CurrentUser(c)
	if !ok {
		c.JSON(401, gin.H{"error": "authentication required"})
		return
	}
	id := c.Param("id")
	if detail && !uuidRE.MatchString(id) {
		c.JSON(400, gin.H{"error": "invalid conversation id"})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	tx, e := a.pool.Begin(ctx)
	if e != nil {
		fail(c, e)
		return
	}
	defer tx.Rollback(ctx)
	if e = lockUser(ctx, tx, u.ID); e != nil {
		fail(c, e)
		return
	}
	if e = strictGuard(ctx, tx, u.ID); e != nil {
		fail(c, e)
		return
	}
	var body []byte
	if detail {
		e = tx.QueryRow(ctx, `SELECT jsonb_build_object('conversation_id',$2::text,'turns',jsonb_agg(data ORDER BY created_at,id)) FROM (SELECT t.id,t.created_at,jsonb_build_object('turn_id',t.id,'kind',t.kind,'hint_level',t.hint_level,'created_at',t.created_at,'metadata',t.metadata,'messages',(SELECT jsonb_agg(jsonb_build_object('role',m.role,'content',m.content) ORDER BY CASE WHEN m.role='user' THEN 0 ELSE 1 END) FROM mentor_messages m WHERE m.turn_id=t.id AND m.user_id=t.user_id)) AS data FROM mentor_turns t WHERE t.user_id=$1::text::uuid AND t.conversation_id=$2::text::uuid AND t.status='completed' ORDER BY t.created_at DESC,t.id DESC LIMIT 50) z HAVING count(*)>0`, u.ID, id).Scan(&body)
	} else {
		e = tx.QueryRow(ctx, `SELECT jsonb_build_object('conversations',COALESCE(jsonb_agg(data ORDER BY created_at DESC,id DESC),'[]'::jsonb)) FROM (SELECT t.id,t.created_at,jsonb_build_object('conversation_id',t.conversation_id,'kind',t.kind,'language',l.slug,'explanation_language',t.explanation_language,'session_id',t.session_id,'review_id',t.review_id,'last_activity',t.created_at) AS data FROM mentor_turns t JOIN programming_languages l ON l.id=t.language_id WHERE t.user_id=$1::text::uuid AND t.status='completed' AND NOT EXISTS(SELECT 1 FROM mentor_turns newer WHERE newer.user_id=t.user_id AND newer.conversation_id=t.conversation_id AND newer.status='completed' AND (newer.created_at,newer.id)>(t.created_at,t.id)) ORDER BY t.created_at DESC,t.id DESC LIMIT 50) z`, u.ID).Scan(&body)
	}
	if e != nil {
		fail(c, e)
		return
	}
	if e = tx.Commit(ctx); e != nil {
		fail(c, e)
		return
	}
	c.Data(200, "application/json", body)
}
func (a *API) list(c *gin.Context) { a.history(c, false) }
func (a *API) get(c *gin.Context)  { a.history(c, true) }
