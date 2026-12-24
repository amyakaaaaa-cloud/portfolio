package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// agentText is one Translation as the agent sees it.
type agentText struct {
	Entry     string   `json:"entry"`
	Lang      string   `json:"lang"`
	Fields    []string `json:"fields"`
	Status    string   `json:"status"`
	Published fields   `json:"published"` // null: not on the site
	Draft     fields   `json:"draft"`     // null: no draft; the text itself if it was taken off the site
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("agent api: %v", err)
	}
}

func apiError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// agentAPI serves /api/agent/: JSON over the Content module with the agent's role. Every response carries noindex.
func agentAPI(a auth, c content) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/agent/{entry}/{lang}", func(w http.ResponseWriter, r *http.Request) {
		entry, lang := r.PathValue("entry"), r.PathValue("lang")
		draft, st, err := c.draft(r.Context(), entry, lang)
		var pub fields
		if err == nil {
			pub, err = c.published(r.Context(), entry, lang)
		}
		switch {
		case errors.Is(err, errUnknown):
			apiError(w, http.StatusNotFound, "unknown entry or language")
		case err != nil:
			log.Printf("agent read %s %s: %v", entry, lang, err)
			apiError(w, http.StatusInternalServerError, "internal error")
		default:
			if st == statusNone || st == statusOnSite { // a withdrawn text goes as the draft: the agent has no other way to read it
				draft = nil
			}
			writeJSON(w, http.StatusOK, agentText{entry, lang, fieldNames(entry), string(st), pub, draft})
		}
	})
	mux.HandleFunc("PUT /api/agent/{entry}/{lang}", func(w http.ResponseWriter, r *http.Request) {
		entry, lang := r.PathValue("entry"), r.PathValue("lang")
		in := fields{}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil {
			apiError(w, http.StatusBadRequest, "body must be a JSON object of text fields")
			return
		}
		for _, name := range fieldNames(entry) {
			if _, ok := in[name]; !ok { // a missing field would silently wipe the text
				apiError(w, http.StatusUnprocessableEntity, "send every field: "+strings.Join(fieldNames(entry), ", "))
				return
			}
		}
		err := c.saveDraft(r.Context(), entry, lang, in)
		switch {
		case errors.Is(err, errUnknown):
			apiError(w, http.StatusNotFound, "unknown entry or language")
		case err != nil:
			log.Printf("agent save %s %s: %v", entry, lang, err)
			apiError(w, http.StatusInternalServerError, "internal error")
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	})
	// The owner's actions answer here too, so the agent gets a clear refusal from the Content module.
	refused := func(w http.ResponseWriter, err error) {
		if errors.Is(err, errForbidden) {
			apiError(w, http.StatusForbidden, "only the owner can do this")
			return
		}
		log.Printf("agent owner action: %v", err) // ownerOnly runs first, so this is a bug
		apiError(w, http.StatusInternalServerError, "internal error")
	}
	mux.HandleFunc("POST /api/agent/{entry}/publish", func(w http.ResponseWriter, r *http.Request) {
		refused(w, c.publish(r.Context(), r.PathValue("entry"), ""))
	})
	mux.HandleFunc("POST /api/agent/{entry}/{lang}/versions/{id}/{action}", func(w http.ResponseWriter, r *http.Request) {
		entry, lang := r.PathValue("entry"), r.PathValue("lang")
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil {
			apiError(w, http.StatusNotFound, "not found")
			return
		}
		switch r.PathValue("action") {
		case "publish":
			refused(w, c.publishDraft(r.Context(), entry, lang, id))
		case "reject":
			refused(w, c.reject(r.Context(), entry, lang, id))
		case "restore":
			refused(w, c.restore(r.Context(), entry, lang, id))
		default:
			apiError(w, http.StatusNotFound, "not found")
		}
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Robots-Tag", "noindex")
		key, found := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !found {
			key = "" // a bare key without the scheme does not count
		}
		ok, err := a.agent(r.Context(), key)
		if err != nil {
			log.Printf("agent key: %v", err)
			apiError(w, http.StatusInternalServerError, "internal error")
			return
		}
		if !ok {
			w.Header().Set("WWW-Authenticate", "Bearer")
			apiError(w, http.StatusUnauthorized, "missing or wrong agent key")
			return
		}
		mux.ServeHTTP(w, r)
	})
}

// agentConfig is where `site agent` sends its requests. The DeepSeek settings use TonyOS's variable names.
type agentConfig struct {
	site, key                string // the site and the agent key
	deepseekURL, deepseekKey string
	model                    string
	client                   *http.Client
}

func agentEnv() agentConfig {
	return agentConfig{
		site:        strings.TrimRight(cmp.Or(os.Getenv("SITE_URL"), "http://localhost:8080"), "/"),
		key:         os.Getenv("AGENT_KEY"),
		deepseekURL: strings.TrimRight(cmp.Or(os.Getenv("DEEPSEEK_BASE_URL"), "https://api.deepseek.com"), "/"),
		deepseekKey: os.Getenv("DEEPSEEK_API_KEY"),
		model:       cmp.Or(os.Getenv("DEEPSEEK_FAST_MODEL"), "deepseek-flash"),
		client:      &http.Client{Timeout: 2 * time.Minute},
	}
}

// call sends one JSON request and decodes the JSON answer into out, if out is not nil.
func (cfg agentConfig) call(ctx context.Context, method, url, bearer string, body, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+bearer)
	req.Header.Set("Content-Type", "application/json")
	res, err := cfg.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(res.Body, 512))
		return fmt.Errorf("%s %s: %s %s", method, url, res.Status, strings.TrimSpace(string(msg)))
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(res.Body).Decode(out)
}

const agentPrompt = `Ты пишешь тексты для личного сайта-портфолио руководителя IT-проектов и команд поддержки.
Ответь одним JSON-объектом ровно с полями %s, значения — строки. Без пояснений.
Пиши коротко, по делу, без канцелярита. Имена людей, компаний и продуктов не переводи.
Не выдумывай факты, цифры и ссылки: чего нет в данных, то оставь пустой строкой.
Ссылки, почту, телефон и коды картинок переноси без изменений, Markdown сохраняй.
Узбекский — только латиница, звук ъ (тутуқ) пиши знаком ʼ (U+02BC): maʼlumot, taʼlim.`

// translateTask is the instruction when the owner gave none.
func translateTask(lang string) string {
	return "Переведи исходный текст RU на язык " + strings.ToUpper(lang) + "."
}

// write asks DeepSeek for a text with exactly these fields; task is what it works from.
func (cfg agentConfig) write(ctx context.Context, names []string, task map[string]any) (fields, error) {
	return cfg.ask(ctx, agentPrompt, names, task)
}

// ask sends DeepSeek the prompt, which has a %s for the names, and returns an answer with exactly these fields.
func (cfg agentConfig) ask(ctx context.Context, prompt string, names []string, task map[string]any) (fields, error) {
	taskJSON, err := json.Marshal(task)
	if err != nil {
		return nil, err
	}
	var completion struct {
		Choices []struct {
			Message struct{ Content string } `json:"message"`
		} `json:"choices"`
	}
	err = cfg.call(ctx, "POST", cfg.deepseekURL+"/chat/completions", cfg.deepseekKey, map[string]any{
		"model": cfg.model,
		"messages": []map[string]string{
			{"role": "system", "content": fmt.Sprintf(prompt, strings.Join(names, ", "))},
			{"role": "user", "content": string(taskJSON)},
		},
		"response_format": map[string]string{"type": "json_object"},
	}, &completion)
	if err != nil {
		return nil, err
	}
	if len(completion.Choices) == 0 {
		return nil, errors.New("DeepSeek returned no answer")
	}
	text := fields{}
	if err := json.Unmarshal([]byte(completion.Choices[0].Message.Content), &text); err != nil {
		return nil, fmt.Errorf("DeepSeek did not return a JSON object of text fields: %w", err)
	}
	for _, name := range names {
		if _, ok := text[name]; !ok { // a missing field would silently wipe the text
			return nil, fmt.Errorf("DeepSeek left out the field %q", name)
		}
	}
	return text, nil
}

// agentCmd is `site agent <entry> <lang> [instruction]`: DeepSeek writes a draft and the agent API saves it.
// Without an instruction it translates from RU. The draft waits in the owner's review queue.
func agentCmd(ctx context.Context, cfg agentConfig, args []string, out io.Writer) error {
	if len(args) < 2 || len(args) > 3 || (args[1] == "ru" && len(args) == 2) {
		return errors.New(`usage: site agent <entry> <lang> ["instruction"]; RU needs an instruction`)
	}
	if cfg.key == "" || cfg.deepseekKey == "" {
		return errors.New("AGENT_KEY and DEEPSEEK_API_KEY are required")
	}
	entry, lang := url.PathEscape(args[0]), url.PathEscape(args[1])
	instruction := translateTask(lang)
	if len(args) == 3 {
		instruction = args[2]
	}

	var target, source agentText
	if err := cfg.call(ctx, "GET", cfg.site+"/api/agent/"+entry+"/"+lang, cfg.key, nil, &target); err != nil {
		return err
	}
	task := map[string]any{"задание": instruction, "язык": lang, "сейчас_на_сайте": target.Published, "черновик": target.Draft}
	if lang != "ru" {
		if err := cfg.call(ctx, "GET", cfg.site+"/api/agent/"+entry+"/ru", cfg.key, nil, &source); err != nil {
			return err
		}
		// Translate what the owner approved; an unreviewed RU draft only while nothing is on the site.
		task["исходный_ru"] = source.Published
		if source.Published == nil {
			task["исходный_ru"] = source.Draft
		}
	}
	draft, err := cfg.write(ctx, target.Fields, task)
	if err != nil {
		return err
	}
	if err := cfg.call(ctx, "PUT", cfg.site+"/api/agent/"+entry+"/"+lang, cfg.key, draft, nil); err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "Черновик %s %s сохранён. Проверьте его в /admin/review.\n", entry, strings.ToUpper(lang))
	return err
}
