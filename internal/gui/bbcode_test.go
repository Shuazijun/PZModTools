package gui

import (
	"strings"
	"testing"

	"pzmodtools/internal/uilang"

	vmarkdown "github.com/vivaui/viva/markdown"
)

func collectAllText(doc *vmarkdown.Document) string {
	var b strings.Builder
	for _, blk := range doc.Blocks {
		if blk.Kind == vmarkdown.Code {
			b.WriteString(blk.Text)
			b.WriteByte('\n')
			continue
		}
		if blk.Kind == vmarkdown.Table {
			for _, cell := range doc.Cells(&blk) {
				for _, sp := range doc.CellSpans(cell) {
					b.WriteString(sp.Text)
				}
				b.WriteByte(' ')
			}
			b.WriteByte('\n')
			continue
		}
		for _, sp := range doc.Spans(&blk) {
			b.WriteString(sp.Text)
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func TestParseBBCodeSampleMod(t *testing.T) {
	sample := strings.Join([]string{
		`[h1]SampleMod — Build 42 示例模组[/h1]`,
		`基于内嵌 [b]SampleUIKit[/b]（零外部依赖）深度重做。`,
		`[h2]一、核心功能一览[/h2]`,
		`[list]`,
		`[*][b]高清底图与小地图增强：[/b]支持 ImagePyramid 图片化底图。`,
		`[*][b]/[/b]：开关小地图。`,
		`[/list]`,
		`[olist]`,
		`[*]第一步。`,
		`[*]点击[b]「启动自动驾驶」[/b]开启。`,
		`[/olist]`,
		`[i]斜体[/i] [strike]删除[/strike] [u]下划线[/u]`,
		`[url=https://steamcommunity.com/sharedfiles/filedetails/?id=123]工坊链接[/url]`,
		`[img]https://example.com/preview.png[/img]`,
		`[quote=Author]引用内容[/quote]`,
		`[hr][/hr]`,
		"[code]\nprint('hi')\n[/code]",
		`[noparse][b]literal[/b][/noparse]`,
		`[table][tr][th]ColA[/th][th]ColB[/th][/tr][tr][td]1[/td][td]2[/td][/tr][/table]`,
		``,
		`Workshop ID: 1234567890`,
		`Mod ID: SampleMod`,
	}, "\n")

	doc := parseBBCodeToDocument(sample)
	if len(doc.Blocks) == 0 {
		t.Fatal("expected parsed blocks")
	}

	// Verify headings
	if doc.Blocks[0].Kind != vmarkdown.Heading || doc.Blocks[0].Level != 1 {
		t.Fatalf("block[0] = %+v, want Heading level 1", doc.Blocks[0])
	}

	foundH2 := false
	foundUnordered := 0
	foundOrderedNums := []int{}
	foundBoldCJK := false
	foundBoldSlash := false
	foundBoldBracket := false
	foundLink := false
	foundImg := false
	foundStrike := false
	foundItalic := false
	foundCodeBlock := false
	foundQuote := false
	foundRule := false
	foundTable := false
	foundLiteral := false

	for i := range doc.Blocks {
		blk := &doc.Blocks[i]
		if blk.Kind == vmarkdown.Heading && blk.Level == 2 {
			foundH2 = true
		}
		if blk.Kind == vmarkdown.Item && blk.Number == 0 {
			foundUnordered++
		}
		if blk.Kind == vmarkdown.Item && blk.Number > 0 {
			foundOrderedNums = append(foundOrderedNums, blk.Number)
		}
		if blk.Quote > 0 {
			foundQuote = true
		}
		if blk.Kind == vmarkdown.Rule {
			foundRule = true
		}
		if blk.Kind == vmarkdown.Code && strings.Contains(blk.Text, "print('hi')") {
			foundCodeBlock = true
		}
		if blk.Kind == vmarkdown.Table && blk.Columns == 2 {
			foundTable = true
		}
		for _, sp := range doc.Spans(blk) {
			if sp.Style&vmarkdown.Bold != 0 && sp.Text == "高清底图与小地图增强：" {
				foundBoldCJK = true
			}
			if sp.Style&vmarkdown.Bold != 0 && sp.Text == "/" {
				foundBoldSlash = true
			}
			if sp.Style&vmarkdown.Bold != 0 && sp.Text == "「启动自动驾驶」" {
				foundBoldBracket = true
			}
			if sp.Link == "https://steamcommunity.com/sharedfiles/filedetails/?id=123" && sp.Text == "工坊链接" {
				foundLink = true
			}
			if sp.Link == "https://example.com/preview.png" && sp.Text == "[图片] https://example.com/preview.png" {
				foundImg = true
			}
			if sp.Style&vmarkdown.Strike != 0 && sp.Text == "删除" {
				foundStrike = true
			}
			if sp.Style&vmarkdown.Italic != 0 && sp.Text == "斜体" {
				foundItalic = true
			}
			if strings.Contains(sp.Text, "[b]literal[/b]") {
				foundLiteral = true
			}
		}
	}

	if !foundH2 || foundUnordered != 2 || len(foundOrderedNums) != 2 || foundOrderedNums[0] != 1 || foundOrderedNums[1] != 2 {
		t.Fatalf("structure mismatch: h2=%v unordered=%d ordered=%v", foundH2, foundUnordered, foundOrderedNums)
	}
	if !foundBoldCJK || !foundBoldSlash || !foundBoldBracket {
		t.Fatalf("CJK bold spans missing: cjk=%v slash=%v bracket=%v", foundBoldCJK, foundBoldSlash, foundBoldBracket)
	}
	if !foundLink || !foundImg || !foundStrike || !foundItalic || !foundCodeBlock || !foundQuote || !foundRule || !foundTable || !foundLiteral {
		t.Fatalf("tag check failed: link=%v img=%v strike=%v italic=%v code=%v quote=%v rule=%v table=%v literal=%v",
			foundLink, foundImg, foundStrike, foundItalic, foundCodeBlock, foundQuote, foundRule, foundTable, foundLiteral)
	}

	// Ensure no raw BBCode tags leaked outside [noparse].
	all := strings.ReplaceAll(collectAllText(doc), "[b]literal[/b]", "")
	for _, leak := range []string{"[b]", "[/b]", "[h1]", "[/h1]", "[h2]", "[/h2]", "[list]", "[/list]", "[olist]", "[/olist]", "[*]", "[img]", "[/img]", "[hr]", "[/hr]"} {
		if strings.Contains(all, leak) {
			t.Errorf("leaked BBCode tag %q in rendered text:\n%s", leak, all)
		}
	}
}

func TestDetectBBCodeWarnings(t *testing.T) {
	if w := detectBBCodeWarnings("[b]clean[/b][noparse][color=red][hr][/noparse]", uilang.EN); w != "" {
		t.Fatalf("unexpected warning for noparse content: %q", w)
	}
	wEN := detectBBCodeWarnings("[color=red]x[/color][hr]", uilang.EN)
	if !strings.Contains(wEN, "[color]") || !strings.Contains(wEN, "[hr]") {
		t.Fatalf("unexpected EN warning: %q", wEN)
	}
	wZH := detectBBCodeWarnings("[color=red]x[/color]", uilang.ZH)
	if !strings.Contains(wZH, "禁用") {
		t.Fatalf("unexpected ZH warning: %q", wZH)
	}
}
