package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// agentApp starts the app with the owner's password and an agent key set by the commands.
func agentApp(t *testing.T) (base, key string) {
	t.Helper()
	base, dbURL := ownerApp(t)
	var out bytes.Buffer
	if err := setAgentKeyCmd(context.Background(), dbURL, &out); err != nil {
		t.Fatal(err)
	}
	return base, strings.TrimSpace(out.String())
}

// api makes one agent API request with the key, if given, and returns the response with its body.
func api(t *testing.T, method, target, key string, body any) (*http.Response, string) {
	t.Helper()
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, target, rd)
	if err != nil {
		t.Fatal(err)
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res, string(b)
}

func heroFields(h hero) map[string]string {
	return map[string]string{"name": h.name, "title": h.title, "subtitle": h.subtitle, "og": "", "seo_title": "", "seo_description": ""}
}

func TestAgentAPINeedsTheKey(t *testing.T) {
	base, key := agentApp(t)
	for _, k := range []string{"", "wrong-key", key + "x"} {
		res, _ := api(t, "GET", base+"/api/agent/hero/ru", k, nil)
		if res.StatusCode != http.StatusUnauthorized {
			t.Errorf("key %q: GET = %d, want 401", k, res.StatusCode)
		}
		if res.Header.Get("X-Robots-Tag") != "noindex" {
			t.Errorf("key %q: 401 lacks X-Robots-Tag: noindex", k)
		}
	}
	if res, _ := api(t, "PUT", base+"/api/agent/hero/ru", "", heroFields(heroes["ru"])); res.StatusCode != http.StatusUnauthorized {
		t.Errorf("PUT without key = %d, want 401", res.StatusCode)
	}
	res, _ := api(t, "GET", base+"/api/agent/hero/ru", key, nil)
	if res.StatusCode != http.StatusOK || res.Header.Get("X-Robots-Tag") != "noindex" {
		t.Fatalf("GET with key = %d, X-Robots-Tag %q; want 200 and noindex", res.StatusCode, res.Header.Get("X-Robots-Tag"))
	}
}

func TestNewAgentKeyRetiresTheOld(t *testing.T) {
	base, dbURL := ownerApp(t)
	var first, second bytes.Buffer
	if err := setAgentKeyCmd(context.Background(), dbURL, &first); err != nil {
		t.Fatal(err)
	}
	if err := setAgentKeyCmd(context.Background(), dbURL, &second); err != nil {
		t.Fatal(err)
	}
	if res, _ := api(t, "GET", base+"/api/agent/hero/ru", strings.TrimSpace(first.String()), nil); res.StatusCode != http.StatusUnauthorized {
		t.Errorf("old key = %d, want 401", res.StatusCode)
	}
	if res, _ := api(t, "GET", base+"/api/agent/hero/ru", strings.TrimSpace(second.String()), nil); res.StatusCode != http.StatusOK {
		t.Errorf("new key = %d, want 200", res.StatusCode)
	}
}

// Agent drafted → the site keeps the old text → owner published → the site shows the new text.
func TestAgentDraftWaitsForTheOwner(t *testing.T) {
	base, key := agentApp(t)
	session, csrf := publishedHero(t, base)
	edited := heroes["en"]
	edited.title = "Title by the agent"

	if res, body := api(t, "PUT", base+"/api/agent/hero/en", key, heroFields(edited)); res.StatusCode != http.StatusNoContent {
		t.Fatalf("agent save = %d %s, want 204", res.StatusCode, body)
	}
	edited.subtitle = "Second try by the agent"
	if res, _ := api(t, "PUT", base+"/api/agent/hero/en", key, heroFields(edited)); res.StatusCode != http.StatusNoContent {
		t.Fatalf("agent edit = %d, want 204", res.StatusCode)
	}

	_, body := api(t, "GET", base+"/api/agent/hero/en", key, nil)
	var got agentText
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatal(err, body)
	}
	if got.Published["title"] != heroes["en"].title || got.Draft["subtitle"] != edited.subtitle {
		t.Errorf("agent reads published %v and draft %v; want the old title on the site and its own edit as the draft", got.Published, got.Draft)
	}
	if page := homeHTML(t, base, "en"); !strings.Contains(page, heroes["en"].title) || strings.Contains(page, edited.title) {
		t.Fatal("the agent's draft reached the site")
	}

	_, page := send(t, "GET", base+"/admin/review", session, nil)
	if !strings.Contains(page, edited.subtitle) {
		t.Fatal("the agent's draft is not in the review queue")
	}
	if res, _ := post(t, base, reviewAction(t, base, session, "en", "publish"), session, csrf); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("owner publish = %d, want 303", res.StatusCode)
	}
	if page := homeHTML(t, base, "en"); !strings.Contains(page, edited.title) {
		t.Fatal("the owner published, but the site still shows the old text")
	}
}

func TestAgentCannotPublishRejectOrRestore(t *testing.T) {
	base, key := agentApp(t)
	session, _ := publishedHero(t, base)
	edited := heroes["ru"]
	edited.title = "Черновик агента"
	api(t, "PUT", base+"/api/agent/hero/ru", key, heroFields(edited))
	_, body := api(t, "GET", base+"/api/agent/hero/ru", key, nil)
	// The queue's button names the draft's version: /admin/review/hero/ru/{id}/publish.
	id := strings.Split(reviewAction(t, base, session, "ru", "publish"), "/")[5]

	paths := []string{"/api/agent/hero/publish"}
	for _, action := range []string{"publish", "reject", "restore"} {
		paths = append(paths, "/api/agent/hero/ru/versions/"+id+"/"+action)
	}
	for _, path := range paths {
		if res, _ := api(t, "POST", base+path, key, nil); res.StatusCode != http.StatusForbidden {
			t.Errorf("POST %s = %d, want 403", path, res.StatusCode)
		}
	}
	if page := homeHTML(t, base, "ru"); strings.Contains(page, edited.title) {
		t.Fatal("the agent's draft reached the site")
	}
	if _, after := api(t, "GET", base+"/api/agent/hero/ru", key, nil); after != body {
		t.Errorf("refused actions changed the Translation:\nbefore %s\nafter  %s", body, after)
	}
}

func TestAgentMustSendEveryField(t *testing.T) {
	base, key := agentApp(t)
	if res, _ := api(t, "PUT", base+"/api/agent/hero/ru", key, map[string]string{"title": "Только заголовок"}); res.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("PUT without name and subtitle = %d, want 422", res.StatusCode)
	}
	if res, _ := api(t, "PUT", base+"/api/agent/nope/ru", key, heroFields(heroes["ru"])); res.StatusCode != http.StatusNotFound {
		t.Errorf("PUT unknown entry = %d, want 404", res.StatusCode)
	}
}

// `site agent hero uz` asks DeepSeek, as TonyOS does, and saves its answer as a draft for review.
func TestAgentCommandTranslatesWithDeepSeek(t *testing.T) {
	base, key := agentApp(t)
	session, _ := publishedHero(t, base)
	translated := map[string]string{"name": "Amir Yusupov", "title": "Yangi sarlavha", "subtitle": "Taʼlim va maʼlumot", "og": "", "seo_title": "", "seo_description": ""}

	var asked map[string]any
	deepseek := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" || r.Header.Get("Authorization") != "Bearer ds-test" {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		json.NewDecoder(r.Body).Decode(&asked)
		answer, _ := json.Marshal(translated)
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": string(answer)}}}})
	}))
	t.Cleanup(deepseek.Close)

	cfg := agentConfig{site: base, key: key, deepseekURL: deepseek.URL, deepseekKey: "ds-test", model: "deepseek-flash", client: http.DefaultClient}
	var out bytes.Buffer
	if err := agentCmd(context.Background(), cfg, []string{"hero", "uz"}, &out); err != nil {
		t.Fatal(err)
	}
	if asked["model"] != "deepseek-flash" {
		t.Errorf("model = %v, want deepseek-flash", asked["model"])
	}
	if prompt, _ := json.Marshal(asked["messages"]); !strings.Contains(string(prompt), heroes["ru"].title) {
		t.Errorf("DeepSeek was not given the RU source: %s", prompt)
	}
	_, page := send(t, "GET", base+"/admin/review", session, nil)
	if !strings.Contains(page, "Yangi sarlavha") {
		t.Fatal("the translated draft is not in the review queue")
	}
	if strings.Contains(homeHTML(t, base, "uz"), "Yangi sarlavha") {
		t.Fatal("the translation reached the site before review")
	}
}
