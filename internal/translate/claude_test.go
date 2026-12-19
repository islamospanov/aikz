package translate

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"aikz/internal/store"
)

const answer = `{"lang":"kk","translations":{"ru":{"tagline":" Боты\n","description":"Один\n\nДва"},"kk":{"tagline":"","description":""},
	"en":{"tagline":"Bots","description":"One"},"th":{"tagline":"บอต","description":"หนึ่ง"},"zh":{"tagline":"机器人","description":"一"}}}`

// fakeAPI отвечает потоком, как Claude API, и запоминает запрос.
func fakeAPI(t *testing.T, text, stop string, got *map[string]any) *Claude {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(body, got); err != nil {
			t.Error(err)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		quoted, _ := json.Marshal(text)
		for _, e := range []string{
			`{"type":"message_start","message":{"id":"m","type":"message","role":"assistant","model":"x","content":[],"stop_reason":null,"usage":{"input_tokens":1,"output_tokens":1}}}`,
			`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":` + string(quoted) + `}}`,
			`{"type":"content_block_stop","index":0}`,
			`{"type":"message_delta","delta":{"stop_reason":"` + stop + `"},"usage":{"output_tokens":5}}`,
			`{"type":"message_stop"}`,
		} {
			typ := strings.Split(e, `"`)[3]
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", typ, e)
		}
	}))
	t.Cleanup(srv.Close)
	return NewClaude("", option.WithBaseURL(srv.URL), option.WithAPIKey("test"), option.WithMaxRetries(0))
}

func TestTranslate(t *testing.T) {
	var req map[string]any
	res, err := fakeAPI(t, answer, "end_turn", &req).Translate(t.Context(), "Acme", store.Text{Tagline: "Боттар", Description: "Бір"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Lang != "kk" || len(res.Texts) != 4 || res.Texts["ru"] != (store.Text{Tagline: "Боты", Description: "Один\n\nДва"}) {
		t.Errorf("ответ разобран неверно: %+v", res)
	}
	if req["model"] != DefaultModel || req["fallbacks"] != "default" || req["stream"] != true {
		t.Errorf("запрос: model=%v fallbacks=%v stream=%v", req["model"], req["fallbacks"], req["stream"])
	}
	if s := fmt.Sprint(req["output_config"]); !strings.Contains(s, "json_schema") || !strings.Contains(s, "additionalProperties:false") {
		t.Errorf("output_config: %s", s)
	}
	if s := fmt.Sprint(req["messages"]); !strings.Contains(s, `"company":"Acme"`) {
		t.Errorf("messages: %s", s)
	}
}

func TestTranslateRejects(t *testing.T) {
	for name, tc := range map[string][2]string{
		"отказ":            {"", "refusal"},
		"обрыв":            {answer, "max_tokens"},
		"не JSON":          {"извините", "end_turn"},
		"нет языка":        {strings.Replace(answer, "หนึ่ง", "", 1), "end_turn"},
		"язык оригинала ?": {strings.Replace(answer, `"lang":"kk"`, `"lang":"other"`, 1), "end_turn"},
	} {
		var req map[string]any
		if res, err := fakeAPI(t, tc[0], tc[1], &req).Translate(t.Context(), "A", store.Text{Tagline: "x", Description: "y"}); err == nil {
			t.Errorf("%s: принят ответ %+v", name, res)
		}
	}
}
