package resolver

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/braedonsaunders/ether/internal/core"
	"github.com/braedonsaunders/ether/internal/releaseparse"
	"github.com/braedonsaunders/ether/internal/releasepolicy"
)

// The gabistream PT-BR merged-profile band design, pinned against the
// v0.3.26 ranking code (upstream keeps changing scoring; this verifies it).
//
// Config mirror (gabistream on aragorn, live config pulled 2026-11-29):
// one profile "PT-BR", no minCustomFormatScore (nil), preferredLanguages
// [pt-BR pt en], ONE quality-order group with all 28 source-resolution
// qualities (positions tie; the custom-format + ether:* total decides),
// custom-ptbr-dual-audio/dual-language 60000, dublado/audio 45000,
// legendado/group-subtitles 30000, group-tier 0, group-bad -50000,
// ether:remux 8000, bluray 6000, webdl 4000, webrip 2000,
// ether:viewer-language 20000, WEB tiers 1700/1650/1600.
//
// Band math with nil minimum:
//   BR audio >= 45000 (dual+dublado stack to ~98000)
//   legendado ceiling 30000 + 8134 built-ins + 1700 WEB t1 = 39834
//   foreign ceiling 8134 + 1700 = 9834
//   banned groups: group-bad -50000 sinks them below everything.

func field(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

var (
	ptbrDefs = []core.CustomFormat{
		{ID: "custom-ptbr-dual-audio", Name: "PT-BR Dual Audio", Specifications: []core.FormatSpecification{
			{Name: "Dual Audio tag", Implementation: "ReleaseTitleSpecification", Required: true, Fields: map[string]json.RawMessage{"value": field(`(?i)\b(BRAZILIAN[-\s._]*DUAL[-\s._]*AUDIO|NACIONAL|DUAL)\b`)}},
			{Name: "encorebr", Implementation: "ReleaseGroupSpecification", Fields: map[string]json.RawMessage{"value": field(`(?:^|-)encorebr$`)}},
		}},
		{ID: "custom-ptbr-dublado", Name: "PT-BR Dublado", Specifications: []core.FormatSpecification{
			{Name: "Dublado tag", Implementation: "ReleaseTitleSpecification", Required: true, Fields: map[string]json.RawMessage{"value": field(`(?i)\b(BRAZILIAN[-\s._]*DUAL[-\s._]*AUDIO|NACIONAL|dublado|brasil[-\s._]*dub|pt[-\s._]*br[-\s._]*dub(s)?|dub(s)?[-\s._]*pt[-\s._]*br|audio[-\s._]*pt[-\s._]*br|br[-\s._]*(dub|audio))\b`)}},
		}},
		{ID: "custom-ptbr-audio", Name: "PT-BR Áudio", Specifications: []core.FormatSpecification{
			{Name: "Brazilian", Implementation: "LanguageSpecification", Fields: map[string]json.RawMessage{"value": field(30), "exceptLanguage": field(false)}},
			{Name: "Portuguese", Implementation: "LanguageSpecification", Fields: map[string]json.RawMessage{"value": field(18), "exceptLanguage": field(false)}},
		}},
		{ID: "custom-ptbr-legendado", Name: "PT-BR Legendado", Specifications: []core.FormatSpecification{
			{Name: "Legendado tag", Implementation: "ReleaseTitleSpecification", Required: true, Fields: map[string]json.RawMessage{"value": field(`(?i:\b(legendado|brazilian(-portuguese)?|brazil|pt[-\s._]*br(asil)?|subtitulado|subtitulada|subtitr|[._-]sub(s|bed|titles)?[._-]|\bsub\b))`)}},
			{Name: "not dual audio", Implementation: "ReleaseTitleSpecification", Negate: true, Required: true, Fields: map[string]json.RawMessage{"value": field(`(?i)\b(BRAZILIAN[-\s._]*DUAL[-\s._]*AUDIO|NACIONAL|DUAL)\b`)}},
			{Name: "not dublado", Implementation: "ReleaseTitleSpecification", Negate: true, Required: true, Fields: map[string]json.RawMessage{"value": field(`(?i)\b(BRAZILIAN[-\s._]*DUAL[-\s._]*AUDIO|NACIONAL|dublado|brasil[-\s._]*dub|pt[-\s._]*br[-\s._]*dub(s)?|dub(s)?[-\s._]*pt[-\s._]*br|audio[-\s._]*pt[-\s._]*br|br[-\s._]*(dub|audio))\b`)}},
			{Name: "encorebr", Implementation: "ReleaseGroupSpecification", Negate: true, Required: true, Fields: map[string]json.RawMessage{"value": field(`(?:^|-)encorebr$`)}},
		}},
		{ID: "custom-ptbr-group-bad", Name: "PT-BR Group Bad", Specifications: []core.FormatSpecification{
			{Name: "ASM", Implementation: "ReleaseGroupSpecification", Fields: map[string]json.RawMessage{"value": field(`(?:^|-)ASM$`)}},
			{Name: "DRENAN", Implementation: "ReleaseGroupSpecification", Fields: map[string]json.RawMessage{"value": field(`(?:^|-)DRENAN$`)}},
		}},
		{ID: "c20f169ef63c5f40c2def54abaf4438e", Name: "WEB Tier 01", Specifications: []core.FormatSpecification{
			{Name: "WEBDL", Implementation: "SourceSpecification", Fields: map[string]json.RawMessage{"value": field(7)}},
		}},
	}
)

func ptbrScores() map[string]int {
	return map[string]int{
		"custom-ptbr-dual-audio":      60000,
		"custom-ptbr-dual-language":   60000,
		"custom-ptbr-dublado":         45000,
		"custom-ptbr-audio":           45000,
		"custom-ptbr-legendado":       30000,
		"custom-ptbr-group-subtitles": 30000,
		"custom-ptbr-group-tier":      0,
		"custom-ptbr-group-bad":       -50000,
		"c20f169ef63c5f40c2def54abaf4438e": 1700, // WEB Tier 01
		"403816d65392c79236dcb6dd591aeda4": 1650, // WEB Tier 02
		"af94e0fe497124d1f9ce732069ec8c3b": 1600, // WEB Tier 03
		"e7718d7a3ce595f289bfee26adc178f5": 5,    // Repack/Proper
		"ae43b294509409a6a13919dedd4764c4": 6,    // Repack2
		"5caaaa1c08c1742aa4342d8c4cc463f2": 7,    // Repack3
		// ether:* built-ins as deployed (live profile score map, 2026-11-29):
		core.SourceFormat(core.SourceRemux):   8000,
		core.SourceFormat(core.SourceBluRay):  6000,
		core.SourceFormat(core.SourceWEBDL):   4000,
		core.SourceFormat(core.SourceWEBRip):  2000,
		core.SourceFormat(core.SourceHDTV):    3,
		core.SourceFormat(core.SourceDVD):     3,
		core.CodecFormat("hevc"):              18,
		core.CodecFormat("av1"):               12,
		core.CodecFormat("h264"):              6,
		core.AudioFormat("truehd"):            20,
		core.AudioFormat("dtshd"):             12,
		core.AudioFormat("eac3"):              16,
		core.AudioFormat("ac3"):               8,
		core.AudioFormat("aac"):               4,
		core.FormatAtmos:                      3,
		core.FormatDolbyVision:                500,
		core.FormatHDR:                        500,
		core.FormatHDR10:                      8,
		core.FormatRepackProper:               6,
		core.FormatLowBitrate:                 -60,
		core.FormatVideoTranscode:             -20,
		core.FormatAudioTranscode:             -15,
		core.FormatAudioDirect:                10,
		core.FormatAtmosPassthrough:           5,
		core.FormatToneMapping:                -15,
		core.FormatPastRetention:              -20,
		core.FormatSeriesYearDiffers:          -10000,
		core.FormatViewerLanguage:             20000,
	}
}

func mustPTBRProfile(t *testing.T) core.QualityProfile {
	t.Helper()
	qualities := []string{
		"remux-2160", "bluray-2160", "webdl-2160", "webrip-2160", "hdtv-2160", "dvd-2160", "unknown-2160",
		"remux-1080", "bluray-1080", "webdl-1080", "webrip-1080", "hdtv-1080", "dvd-1080", "unknown-1080",
		"remux-720", "bluray-720", "webdl-720", "webrip-720", "hdtv-720", "dvd-720", "unknown-720",
	}
	if err := core.QualityOrderError([]core.QualityItem{{Qualities: qualities}}); err != "" {
		t.Fatalf("quality order: %s", err)
	}
	return core.QualityProfile{
		Name:               "PT-BR",
		CustomFormatScores: ptbrScores(),
		QualityOrder:       []core.QualityItem{{Name: "Any resolution, BR-audio first", Qualities: qualities}},
		PreferredLanguages: []string{"pt-BR", "pt", "en"},
		MaxHeight:          2160,
	}
}

func ptbrRel(name string, group string, langs ...string) core.Release {
	return core.Release{ID: name, Name: name, Info: core.ReleaseInfo{
		Height: 2160, Source: core.SourceWEBDL, VideoCodec: "h264",
		Group: group, Languages: langs,
	}}
}

func ptbrForeign(name, group string) core.Release {
	return ptbrRel(name, group, "english")
}

// ptbrService builds a resolver Service with the deployed PT-BR profile
// and custom formats, so tests score through the production path
// (scoreRelease) exactly as the deployed instance does.
func ptbrService(t *testing.T) *Service {
	t.Helper()
	cfg := testCfg()
	cfg.Quality.Profiles = []core.QualityProfile{mustPTBRProfile(t)}
	cfg.Quality.Default = "PT-BR"
	cfg.Resolver.CustomFormats = ptbrDefs
	scorer, err := NewFormatScorer(ptbrDefs)
	if err != nil {
		t.Fatalf("scorer: %v", err)
	}
	s := New(&fakeIndexer{}, nil, nil, cfg, Options{})
	s.scorer = scorer
	s.scorerErr = nil
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestPTBRBandOrdering(t *testing.T) {
	s := ptbrService(t)
	profile := mustPTBRProfile(t)
	title := &core.Title{Key: core.MovieKey(42), Type: core.TypeMovie, Title: "El Faro", Year: 2024,
		Runtime: 110 * time.Minute, Language: "es"}

	type named struct {
		why string
		rel core.Release
	}
	cases := []named{
		{"dual audio (BR + original)", ptbrRel("El.Faro.2024.2160p.WEB-DL.DUAL.AUDIO.DUBLADO-GRP", "GRP", "portuguese-brazil", "spanish")},
		{"dublado tag", ptbrRel("El.Faro.2024.2160p.WEB-DL.DUBLADO-GRP", "GRP", "portuguese-brazil")},
		{"legendado (pt-br subs)", func() core.Release {
			r := ptbrForeign("El.Faro.2024.2160p.WEB-DL.LEGENDADO-GRP", "GRP")
			r.Info.SubtitleLanguages = []string{"portuguese-brazil"}
			return r
		}()},
		{"plain foreign", ptbrForeign("El.Faro.2024.2160p.WEB-DL-GRP", "GRP")},
		{"banned group", ptbrRel("El.Faro.2024.2160p.WEB-DL-ASM", "ASM", "english")},
	}
	type result struct {
		id string
		cf int
	}
	results := make([]result, 0, len(cases))
	var cands []RankingCandidate
	for _, tc := range cases {
		sc, err := s.scoreRelease(withParsed(tc.rel), profile, core.ClientCaps{}, title, releasepolicy.Result{}, formatFacts{})
		if err != nil {
			t.Fatalf("%s: score: %v", tc.why, err)
		}
		t.Logf("%-32s cf=%d", tc.why, sc.total)
		results = append(results, result{tc.rel.ID, sc.total})
		cands = append(cands, RankingCandidate{Release: tc.rel, LanguageOK: true, CustomFormatScore: sc.total})
	}
	// Band arithmetic from the deployed score map:
	if results[0].cf < 45000 || results[1].cf < 45000 {
		t.Errorf("BR-audio releases scored below the 45000 band: %+v", results)
	}
	if results[2].cf < 30000 || results[2].cf > 45000 {
		t.Errorf("legendado outside its band (want 30000..44999): cf=%d", results[2].cf)
	}
	if results[3].cf >= 30000 {
		t.Errorf("plain foreign reached the legendado band: cf=%d (ceiling ~9834)", results[3].cf)
	}
	if results[4].cf >= 0 {
		t.Errorf("banned group did not sink below 0: cf=%d", results[4].cf)
	}
	// The -50000 veto must apply on top of BR-audio tags too: the same
	// dublado release with the banned group scores exactly 50000 lower than
	// with a clean group.
	sameRelease := ptbrRel("El.Faro.2024.2160p.WEB-DL.DUBLADO-GRP", "GRP", "portuguese-brazil")
	scSame, err := s.scoreRelease(withParsed(sameRelease), profile, core.ClientCaps{}, title, releasepolicy.Result{}, formatFacts{})
	if err != nil {
		t.Fatalf("same release: %v", err)
	}
	bannedRel := ptbrRel("El.Faro.2024.2160p.WEB-DL.DUBLADO-ASM", "ASM", "portuguese-brazil")
	scBannedRel, err := s.scoreRelease(withParsed(bannedRel), profile, core.ClientCaps{}, title, releasepolicy.Result{}, formatFacts{})
	if err != nil {
		t.Fatalf("banned dublado: %v", err)
	}
	if scBannedRel.total != scSame.total-50000 {
		t.Errorf("group-bad veto != -50000: banned cf=%d, clean cf=%d, delta=%d", scBannedRel.total, scSame.total, scSame.total-scBannedRel.total)
	}
	SortRankingCandidates(cands, profile, title)
	got := make([]string, 0, len(cands))
	for _, c := range cands {
		got = append(got, c.Release.ID)
	}
	brAudio := map[string]bool{results[0].id: true, results[1].id: true}
	if !brAudio[got[0]] || !brAudio[got[1]] {
		t.Errorf("BR audio did not take the top two: %v", got)
	}
	if got[2] != results[2].id {
		t.Errorf("legendado did not rank third: %v", got)
	}
	if got[3] != results[3].id {
		t.Errorf("foreign did not rank fourth: %v", got)
	}
	if got[4] != results[4].id {
		t.Errorf("banned group did not rank last: %v", got)
	}
}

func TestPTBRLanguageBeatsResolution(t *testing.T) {
	s := ptbrService(t)
	profile := mustPTBRProfile(t)
	title := &core.Title{Key: core.MovieKey(43), Type: core.TypeMovie, Title: "El Faro", Year: 2024,
		Runtime: 110 * time.Minute, Language: "es"}

	// A 720p BR-audio release must beat a 2160p foreign one: the single
	// quality-order group ties position, the CF total decides.
	br720 := ptbrRel("El.Faro.2024.720p.WEB-DL.DUBLADO-GRP", "GRP", "portuguese-brazil")
	br720.Info.Height = 720
	foreign2160 := ptbrForeign("El.Faro.2024.2160p.WEB-DL-GRP", "GRP")
	scBr, err := s.scoreRelease(withParsed(br720), profile, core.ClientCaps{}, title, releasepolicy.Result{}, formatFacts{})
	if err != nil {
		t.Fatalf("br720: %v", err)
	}
	scFor, err := s.scoreRelease(withParsed(foreign2160), profile, core.ClientCaps{}, title, releasepolicy.Result{}, formatFacts{})
	if err != nil {
		t.Fatalf("foreign: %v", err)
	}
	if scBr.total <= scFor.total {
		t.Fatalf("720p BR-audio cf=%d did not outscore 2160p foreign cf=%d", scBr.total, scFor.total)
	}
	c := []RankingCandidate{
		{Release: foreign2160, LanguageOK: true, CustomFormatScore: scFor.total},
		{Release: br720, LanguageOK: true, CustomFormatScore: scBr.total},
	}
	SortRankingCandidates(c, profile, title)
	if c[0].Release.ID != br720.ID {
		t.Errorf("720p BR-audio did not rank above 2160p foreign: first=%s", c[0].Release.ID)
	}
}

func TestPTBRForeignCeiling(t *testing.T) {
	s := ptbrService(t)
	profile := mustPTBRProfile(t)
	title := &core.Title{Key: core.MovieKey(44), Type: core.TypeMovie, Title: "El Faro", Year: 2024,
		Runtime: 110 * time.Minute, Language: "es"}

	// The best foreign releases (remux; WEB-DL tier 1 + repack) must stay
	// under the legendado floor of 30000.
	remux := core.Release{ID: "remux", Name: "El.Faro.2024.2160p.BluRay.REMUX.HEVC.TrueHD-GRP"}
	remux = withParsed(remux)
	scRemux, err := s.scoreRelease(remux, profile, core.ClientCaps{}, title, releasepolicy.Result{}, formatFacts{})
	if err != nil {
		t.Fatalf("remux: %v", err)
	}
	web := core.Release{ID: "web", Name: "El.Faro.2024.2160p.WEB-DL.REPACK-GRP"}
	web = withParsed(web)
	scWeb, err := s.scoreRelease(web, profile, core.ClientCaps{}, title, releasepolicy.Result{}, formatFacts{})
	if err != nil {
		t.Fatalf("web: %v", err)
	}
	t.Logf("foreign remux ceiling cf=%d, foreign WEB-DL t1+repack ceiling cf=%d", scRemux.total, scWeb.total)
	if scRemux.total >= 30000 || scWeb.total >= 30000 {
		t.Errorf("foreign ceiling reached the legendado band: remux=%d web=%d (must be < 30000)", scRemux.total, scWeb.total)
	}
	if scRemux.total < 8000 || scWeb.total < 1700 {
		t.Errorf("built-in scores missing: remux=%d web=%d", scRemux.total, scWeb.total)
	}
}

func TestPTBRLanguageNamesParse(t *testing.T) {
	// The LanguageSpecification values (18=portuguese, 30=brazilian) must
	// still resolve to what the deployed definitions expect.
	if releaseparse.LanguagePortugueseBrazil != "portuguese-brazil" {
		t.Errorf("LanguagePortugueseBrazil changed: %q", releaseparse.LanguagePortugueseBrazil)
	}
	for _, n := range []string{"portuguese-brazil", "BRAZILIAN", "Portuguese (Brazil)"} {
		got := releaseparse.LanguageName(n)
		if got != releaseparse.LanguagePortugueseBrazil {
			t.Errorf("LanguageName(%q) = %q, want portuguese-brazil", n, got)
		}
	}
	// LEGENDADO in a release name still parses as a pt-br subtitle tag.
	info := releaseparse.Parse("Show.2024.S01E01.1080p.WEB-DL.LEGENDADO")
	found := false
	for _, l := range info.SubtitleLanguages {
		if l == releaseparse.LanguagePortugueseBrazil {
			found = true
		}
	}
	if !found {
		t.Errorf("LEGENDADO no longer parses as pt-br subtitles: %+v", info.SubtitleLanguages)
	}
}
