package server

import (
	"context"
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"aikz/internal/store"
	"aikz/internal/translate"
)

// fakeTranslator переводит только карточку name, чужие из общей базы не трогает.
type fakeTranslator struct {
	name  string
	calls int
	err   error
	hook  func()
}

func (f *fakeTranslator) Translate(_ context.Context, company string, text store.Text) (*translate.Result, error) {
	if company != f.name {
		return nil, errors.New("чужая карточка")
	}
	f.calls++
	if f.hook != nil {
		f.hook()
	}
	if f.err != nil {
		return nil, f.err
	}
	res := &translate.Result{Lang: "ru", Texts: map[string]store.Text{}}
	for _, l := range []string{"kk", "en", "th", "zh"} {
		res.Texts[l] = store.Text{Tagline: l + ":" + text.Tagline, Description: l + ":" + text.Description}
	}
	return res, nil
}

func TestAutoTranslation(t *testing.T) {
	s, st := testServer(t)
	ctx := t.Context()
	n := time.Now().UnixNano()
	c := &store.Company{Name: fmt.Sprintf("Перевод %d", n), Tagline: fmt.Sprintf("слоган%d", n), Description: "Первый\nВторой",
		Status: store.StatusPending, Categories: []string{"genai"}}
	if err := st.SaveCompany(ctx, c); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.DeleteCompany(context.Background(), c.ID) })
	tr := &fakeTranslator{name: c.Name}
	w := translate.NewWorker(st, tr)
	pass := func(wantCalls int) {
		t.Helper()
		if err := w.Pass(ctx); err != nil {
			t.Fatal(err)
		}
		if tr.calls != wantCalls {
			t.Fatalf("переводов %d, нужно %d", tr.calls, wantCalls)
		}
	}
	get := func(lang string) *store.Company {
		t.Helper()
		got, err := st.Company(ctx, store.CompanyFilter{ID: c.ID, Lang: lang})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}

	pass(0) // до модерации не переводим
	if err := st.SetCompanyStatus(ctx, c.ID, store.StatusPublished, ""); err != nil {
		t.Fatal(err)
	}
	pass(1)
	pass(1) // второй раз не нужно

	if got := get("en"); got.Translation == nil || got.Translation.Tagline != "en:"+c.Tagline || got.Tagline != c.Tagline || got.TextLang != "ru" {
		t.Errorf("английский: %+v", got)
	}
	if got := get("ru"); got.Translation != nil || got.Shown().Tagline != c.Tagline {
		t.Errorf("на языке оригинала перевод не нужен: %+v", got.Translation)
	}
	if got := get(""); got.Translation != nil {
		t.Error("без языка пришёл перевод")
	}
	r := httptest.NewRequest("GET", "/api/companies/"+c.Slug, nil)
	r.Header.Set("X-Lang", "zh")
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, r)
	if body := rec.Body.String(); !strings.Contains(body, `"tagline":"`+c.Tagline) || !strings.Contains(body, `"translation":{"tagline":"zh:`) {
		t.Errorf("API: %s", body)
	}
	if list, err := st.Companies(ctx, store.CompanyFilter{Query: "th:" + c.Tagline}); err != nil || len(list) != 1 {
		t.Errorf("поиск по переводу: %d, %v", len(list), err)
	}

	// Текст поправили: старый перевод сразу скрыт, новый делается заново.
	c.Description = "Новый текст"
	if err := st.SaveCompany(ctx, c); err != nil {
		t.Fatal(err)
	}
	if got := get("en"); got.Translation != nil || got.TextLang != "" {
		t.Error("виден устаревший перевод")
	}
	// Текст поправили ещё раз, пока шёл перевод: результат выбрасываем.
	tr.hook = func() {
		tr.hook = nil
		c.Description = "Самый новый текст"
		if err := st.SaveCompany(ctx, c); err != nil {
			t.Error(err)
		}
	}
	pass(2)
	if get("en").Translation != nil {
		t.Error("сохранён перевод с прежнего текста")
	}
	// После ошибки сразу не повторяем, но новый текст переводим.
	tr.err = errors.New("сбой")
	pass(3)
	pass(3)
	tr.err = nil
	c.Description = "Текст после сбоя"
	if err := st.SaveCompany(ctx, c); err != nil {
		t.Fatal(err)
	}
	pass(4)
	if got := get("kk"); got.Translation == nil || got.Translation.Description != "kk:Текст после сбоя" {
		t.Errorf("казахский: %+v", got.Translation)
	}
	// Правка города перевод не сбрасывает.
	c.City = "Алматы"
	if err := st.SaveCompany(ctx, c); err != nil {
		t.Fatal(err)
	}
	pass(4)
}
