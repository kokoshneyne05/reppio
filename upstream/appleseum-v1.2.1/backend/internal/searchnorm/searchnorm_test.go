package searchnorm

import (
	_ "embed"
	"encoding/json"
	"testing"
)

//go:embed testdata/cases.json
var goldenCasesRaw []byte

type goldenCases struct {
	Normalize []struct {
		Input   string `json:"input"`
		Norm    string `json:"norm"`
		Compact string `json:"compact"`
	} `json:"normalize"`
	Translit []struct {
		Input    string `json:"input"`
		Translit string `json:"translit"`
	} `json:"translit"`
	Matches []struct {
		Fields []string `json:"fields"`
		Query  string   `json:"query"`
		Want   bool     `json:"want"`
	} `json:"matches"`
}

func TestGoldenCases(t *testing.T) {
	var cases goldenCases
	if err := json.Unmarshal(goldenCasesRaw, &cases); err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases.Normalize {
		gotNorm := Normalize(tc.Input)
		gotCompact := NormalizeCompact(tc.Input)
		if gotNorm != tc.Norm || gotCompact != tc.Compact {
			t.Errorf("Normalize(%q) = (%q, %q), want (%q, %q)", tc.Input, gotNorm, gotCompact, tc.Norm, tc.Compact)
		}
	}
	for _, tc := range cases.Translit {
		gotTranslit := Transliterate(Normalize(tc.Input))
		if gotTranslit != tc.Translit {
			t.Errorf("Transliterate(Normalize(%q)) = %q, want %q", tc.Input, gotTranslit, tc.Translit)
		}
	}
	for _, tc := range cases.Matches {
		doc := PrepareDoc(tc.Fields...)
		q := PrepareQuery(tc.Query)
		if got := doc.Matches(q); got != tc.Want {
			t.Errorf("PrepareDoc(%v).Matches(%q) = %v, want %v", tc.Fields, tc.Query, got, tc.Want)
		}
	}
}

func TestFoldMixedLatinCyrillicPreservesNonHomoglyphs(t *testing.T) {
	if got := Normalize("iOSПриложение"); got != "iosприложение" {
		t.Fatalf("Normalize(iOSПриложение) = %q, want iosприложение", got)
	}
	if got := Normalize("SberБанк"); got != "sberбанк" {
		t.Fatalf("Normalize(SberБанк) = %q, want sberбанк", got)
	}
	if !PrepareDoc("iOSПриложение").Matches(PrepareQuery("ios")) {
		t.Fatal("expected ios query to match iOSПриложение")
	}
	if !PrepareDoc("SberБанк").Matches(PrepareQuery("sber")) {
		t.Fatal("expected sber query to match SberБанк")
	}
}

func TestRelevanceRankOrdering(t *testing.T) {
	item := func(name string, aliases []string, extra ...string) (Field, []Field, Doc) {
		fields := append([]string{name}, aliases...)
		fields = append(fields, extra...)
		return PrepareField(name), PrepareFields(aliases), PrepareDoc(fields...)
	}
	vkontakteN, vkontakteA, vkontakteD := item("ВКонтакте", nil)
	vkMusicN, vkMusicA, vkMusicD := item("VK Музыка", nil)
	sovkomN, sovkomA, sovkomD := item("Совкомбанк", nil)
	lentaN, lentaA, lentaD := item("Лента", []string{"доставка", "магазин"})
	dzenN, dzenA, dzenD := item("Дзен", nil, "VK LLC")

	qVkCyr := PrepareQuery("вк")
	rVkontakte := RelevanceRank(vkontakteN, vkontakteA, vkontakteD, qVkCyr)
	rVkMusic := RelevanceRank(vkMusicN, vkMusicA, vkMusicD, qVkCyr)
	rSovkom := RelevanceRank(sovkomN, sovkomA, sovkomD, qVkCyr)
	rLenta := RelevanceRank(lentaN, lentaA, lentaD, qVkCyr)
	rDzen := RelevanceRank(dzenN, dzenA, dzenD, qVkCyr)
	if !(rVkontakte < rVkMusic && rVkMusic < rSovkom && rSovkom < rLenta && rLenta < rDzen) {
		t.Fatalf("unexpected rank order for 'вк': ВКонтакте=%d VKМузыка=%d Совкомбанк=%d Лента=%d Дзен=%d",
			rVkontakte, rVkMusic, rSovkom, rLenta, rDzen)
	}

	qVkLat := PrepareQuery("vk")
	rVkMusicLat := RelevanceRank(vkMusicN, vkMusicA, vkMusicD, qVkLat)
	rVkontakteLat := RelevanceRank(vkontakteN, vkontakteA, vkontakteD, qVkLat)
	rSovkomLat := RelevanceRank(sovkomN, sovkomA, sovkomD, qVkLat)
	rLentaLat := RelevanceRank(lentaN, lentaA, lentaD, qVkLat)
	rDzenLat := RelevanceRank(dzenN, dzenA, dzenD, qVkLat)
	if !(rVkMusicLat < rVkontakteLat && rVkontakteLat < rSovkomLat && rSovkomLat < rLentaLat && rLentaLat < rDzenLat) {
		t.Fatalf("unexpected rank order for 'vk': VKМузыка=%d ВКонтакте=%d Совкомбанк=%d Лента=%d Дзен=%d",
			rVkMusicLat, rVkontakteLat, rSovkomLat, rLentaLat, rDzenLat)
	}

	maxN, maxA, maxD := item("MAX", nil)
	if got := RelevanceRank(maxN, maxA, maxD, PrepareQuery("макс")); got != 1 {
		t.Fatalf("expected MAX translit exact match rank=1, got %d", got)
	}
	tbankN, tbankA, tbankD := item("Т-Банк", []string{"тинькофф"})
	if got := RelevanceRank(tbankN, tbankA, tbankD, PrepareQuery("тинькофф")); got != 8 {
		t.Fatalf("expected Т-Банк exact alias rank=8, got %d", got)
	}
}
