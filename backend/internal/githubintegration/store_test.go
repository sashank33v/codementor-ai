package githubintegration

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sashank33v/codementor-ai/backend/internal/auth"
)

func TestGitHubStoreIntegration(t *testing.T) {
	db := os.Getenv("CODEMENTOR_TEST_DATABASE_URL")
	if db == "" {
		t.Skip("test database not configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	pool, e := pgxpool.New(ctx, db)
	if e != nil {
		t.Fatal(e)
	}
	defer pool.Close()
	var user, other, review, q, sid, submission string
	var externalID int64
	for _, id := range []*string{&user, &other} {
		if e = pool.QueryRow(ctx, `INSERT INTO users(display_name) VALUES('F11 mock integration fixture') RETURNING id::text`).Scan(id); e != nil {
			t.Fatal(e)
		}
		defer pool.Exec(context.Background(), `DELETE FROM users WHERE id=$1::text::uuid`, *id)
	}
	if e = pool.QueryRow(ctx, `SELECT (random()*1000000000000)::bigint+1000000000000`).Scan(&externalID); e != nil {
		t.Fatal(e)
	}
	if e = pool.QueryRow(ctx, `INSERT INTO code_reviews(user_id,language_id,source_code,status,summary,completed_at) SELECT $1::text::uuid,id,'print(0)','completed','F11 fixture',now() FROM programming_languages WHERE slug='python' RETURNING id::text`, user).Scan(&review); e != nil {
		t.Fatal(e)
	}
	if _, e = pool.Exec(ctx, `INSERT INTO review_suggestions(review_id,title,explanation,suggested_code,verification_status,tests_total,tests_passed,verified_at) VALUES($1::text::uuid,'Fix','Fixture','print(1)','passed',1,1,now())`, review); e != nil {
		t.Fatal(e)
	}
	if e = pool.QueryRow(ctx, `INSERT INTO questions(requested_by,language_id,title,topic,difficulty,description,generation_model,fingerprint,status,validated_at,generation_metadata) SELECT $1::text::uuid,id,'F11 fixture','sum_multiples','easy','Public problem','test',repeat('b',64),'validated',now(),'{"contract_version":"f7-contract-v1"}'::jsonb FROM programming_languages WHERE slug='python' RETURNING id::text`, user).Scan(&q); e != nil {
		t.Fatal(e)
	}
	if e = pool.QueryRow(ctx, `INSERT INTO practice_sessions(user_id,question_id,mode,f8_managed,status,completed_at) VALUES($1::text::uuid,$2::text::uuid,'guided',true,'submitted',now()) RETURNING id::text`, user, q).Scan(&sid); e != nil {
		t.Fatal(e)
	}
	if e = pool.QueryRow(ctx, `INSERT INTO submissions(session_id,user_id,question_id,source_code,status,verdict,completed_at) VALUES($1::text::uuid,$2::text::uuid,$3::text::uuid,'print(2)','completed','accepted',now()) RETURNING id::text`, sid, user, q).Scan(&submission); e != nil {
		t.Fatal(e)
	}
	a, e := NewAPI(pool, strings.Repeat("a", 64))
	if e != nil {
		t.Fatal(e)
	}
	r := fixtureRepo()
	r.Owner.ID = externalID
	writes := 0
	remoteCalls := 0
	a.gh = &ghClient{&http.Client{Transport: transport(func(req *http.Request) (*http.Response, error) {
		remoteCalls++
		if req.Header.Get("Authorization") != "Bearer "+testToken || req.URL.Host != "api.github.com" {
			t.Fatal("credential/origin")
		}
		if req.Method != "GET" {
			writes++
		}
		p := req.URL.Path
		switch {
		case p == "/user":
			return response(200, identity{ID: externalID, Login: "owner"}), nil
		case p == "/user/repos":
			return response(200, []repository{r}), nil
		case p == r.endpoint():
			return response(200, r), nil
		case p == r.endpoint()+"/branches/main":
			return response(200, map[string]any{"commit": map[string]string{"sha": baseSHA}}), nil
		case p == r.endpoint()+"/contents/src/demo.py":
			return response(200, map[string]any{"type": "file", "path": "src/demo.py", "sha": baseSHA, "size": 8, "encoding": "base64", "content": "cHJpbnQoMSk="}), nil
		case strings.HasPrefix(p, r.endpoint()+"/contents/codementor/") && req.Method == "GET":
			return response(404, nil), nil
		case p == r.endpoint()+"/commits":
			return response(200, []any{map[string]any{"sha": baseSHA, "author": r.Owner, "commit": map[string]any{"message": "Example", "author": map[string]any{"date": time.Now().UTC()}}}}), nil
		case p == r.endpoint()+"/pulls" && req.Method == "GET":
			return response(200, []any{map[string]any{"number": 1, "user": r.Owner, "title": "Example PR", "created_at": time.Now().UTC()}}), nil
		case p == r.endpoint()+"/git/refs":
			var b map[string]string
			json.NewDecoder(req.Body).Decode(&b)
			return response(201, map[string]any{"ref": b["ref"], "object": map[string]string{"sha": baseSHA}}), nil
		case strings.HasPrefix(p, r.endpoint()+"/contents/codementor/") && req.Method == "PUT":
			return response(201, map[string]any{"commit": map[string]string{"sha": commitSHA}}), nil
		case p == r.endpoint()+"/pulls" && req.Method == "POST":
			return response(201, map[string]int{"number": 7}), nil
		}
		t.Fatal("unexpected mock request", req.Method, p)
		return nil, errRemote
	})}}
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("authenticated_user", auth.User{ID: c.Request.Header.Get("X-Test-User")})
		c.Next()
	})
	// Authentication is injected ONLY inside this isolated test router; live smoke checks actual JWT middleware.
	g := router.Group("/github")
	g.POST("/connection", a.wrap(a.connect, true, false))
	g.GET("/connection", a.wrap(a.status, false, true))
	g.DELETE("/connection", a.wrap(a.disconnect, false, true))
	g.POST("/repositories/sync", a.wrap(a.syncRepos, true, false))
	g.GET("/repositories", a.wrap(a.listRepos, false, false))
	g.GET("/repositories/:id/file", a.wrap(a.importFile, true, false))
	g.POST("/repositories/:id/activity/sync", a.wrap(a.syncActivity, true, false))
	g.GET("/activity", a.wrap(a.activity, false, false))
	g.POST("/publish-jobs", a.wrap(a.preview, true, false))
	g.GET("/publish-jobs/:id", a.wrap(a.getJob, false, false))
	g.POST("/publish-jobs/:id/approve", a.approve)
	g.POST("/publish-jobs/:id/cancel", a.wrap(a.cancel, false, false))
	request := func(who, method, path string, status int, body any) map[string]any {
		t.Helper()
		b, _ := json.Marshal(body)
		req := httptest.NewRequest(method, "/github"+path, strings.NewReader(string(b)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Test-User", who)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != status || strings.Contains(w.Body.String(), testToken) {
			t.Fatalf("%s %s expected %d got %d: %s", method, path, status, w.Code, w.Body.String())
		}
		var out map[string]any
		if e := json.Unmarshal(w.Body.Bytes(), &out); e != nil {
			t.Fatal(e)
		}
		return out
	}
	request(user, "POST", "/connection", 400, map[string]any{"token": testToken, "consent_github_access": false})
	request(user, "POST", "/connection", 201, map[string]any{"token": testToken, "consent_github_access": true})
	var encrypted []byte
	if e = pool.QueryRow(ctx, `SELECT access_token_ciphertext FROM github_connections WHERE user_id=$1::text::uuid`, user).Scan(&encrypted); e != nil || len(encrypted) == 0 || strings.Contains(string(encrypted), testToken) {
		t.Fatal("credential storage", e)
	}
	request(user, "POST", "/repositories/sync", 200, nil)
	request(user, "POST", "/repositories/sync", 200, nil)
	items := request(user, "GET", "/repositories", 200, nil)["repositories"].([]any)
	if len(items) != 1 {
		t.Fatal(items)
	}
	repoID := items[0].(map[string]any)["id"].(string)
	if len(request(other, "GET", "/repositories", 200, nil)["repositories"].([]any)) != 0 {
		t.Fatal("owner isolation")
	}
	if request(user, "GET", "/repositories/"+repoID+"/file?path=src/demo.py", 200, nil)["source_code"] != "print(1)" {
		t.Fatal("import")
	}
	request(user, "GET", "/repositories/"+repoID+"/file?path=.env", 400, nil)
	request(other, "GET", "/repositories/"+repoID+"/file?path=src/demo.py", 404, nil)
	request(user, "POST", "/repositories/"+repoID+"/activity/sync", 200, nil)
	request(user, "POST", "/repositories/"+repoID+"/activity/sync", 200, nil)
	act := request(user, "GET", "/activity", 200, nil)
	if act["commits"] != float64(1) || act["pull_requests"] != float64(1) {
		t.Fatal(act)
	}
	p := map[string]any{"repository_id": repoID, "kind": "review_fix", "source_id": review, "path": "codementor/fix.py", "idempotency_key": "11111111-1111-1111-1111-111111111111"}
	j := request(user, "POST", "/publish-jobs", 201, p)
	id := j["id"].(string)
	if j["content"] != "print(1)" || writes != 0 {
		t.Fatal("preview side effect")
	}
	if request(user, "POST", "/publish-jobs", 200, p)["id"] != id {
		t.Fatal("idempotency")
	}
	request(other, "GET", "/publish-jobs/"+id, 404, nil)
	request(user, "POST", "/publish-jobs/"+id+"/approve", 409, map[string]any{"approve": true, "approval_digest": strings.Repeat("0", 64)})
	if writes != 0 {
		t.Fatal("unapproved write")
	}
	d := j["metadata"].(map[string]any)["approval_digest"]
	request(user, "POST", "/publish-jobs/"+id+"/approve", 200, map[string]any{"approve": true, "approval_digest": d})
	if writes != 3 {
		t.Fatal("expected exactly branch/commit/PR")
	}
	request(user, "POST", "/publish-jobs/"+id+"/approve", 409, map[string]any{"approve": true, "approval_digest": d})
	if writes != 3 {
		t.Fatal("duplicate write")
	}
	if request(user, "GET", "/publish-jobs/"+id, 200, nil)["result_commit_sha"] != commitSHA {
		t.Fatal("persisted result")
	}
	p["kind"] = "solution"
	p["source_id"] = submission
	p["path"] = "codementor/solution.py"
	p["idempotency_key"] = "22222222-2222-2222-2222-222222222222"
	j = request(user, "POST", "/publish-jobs", 201, p)
	if j["content"] != "print(2)" {
		t.Fatal("solution source")
	}
	request(user, "POST", "/publish-jobs/"+j["id"].(string)+"/cancel", 200, nil)
	if _, e = pool.Exec(ctx, `INSERT INTO practice_sessions(user_id,question_id,mode,f8_managed,expires_at) VALUES($1::text::uuid,$2::text::uuid,'strict',true,now()+interval '5 minutes')`, user, q); e != nil {
		t.Fatal(e)
	}
	before := remoteCalls
	request(user, "GET", "/repositories", 409, nil)
	request(user, "GET", "/publish-jobs/"+id, 409, nil)
	request(user, "POST", "/repositories/sync", 409, nil)
	if remoteCalls != before {
		t.Fatal("strict remote access")
	}
	request(user, "DELETE", "/connection", 200, nil)
	var revoked bool
	if e = pool.QueryRow(ctx, `SELECT status='revoked' AND access_token_ciphertext IS NULL AND encryption_key_id IS NULL FROM github_connections WHERE user_id=$1::text::uuid`, user).Scan(&revoked); e != nil || !revoked {
		t.Fatal("revocation", e)
	}
}
