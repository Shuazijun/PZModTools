package gui

import (
	"strings"

	"pzmodtools/internal/uilang"

	vmarkdown "github.com/vivaui/viva/markdown"
)

type listCtx struct {
	ordered bool
	nextNum int
}

type bbTokenKind uint8

const (
	bbText bbTokenKind = iota
	bbTag
)

type bbToken struct {
	kind    bbTokenKind
	text    string
	closing bool
	name    string // lowercased tag name
	attr    string // attribute after '=', trimmed and unquoted
}

// parseBBCodeToDocument converts Steam Workshop BBCode directly into a Viva
// markdown.Document AST without passing through Markdown text (avoiding
// CommonMark CJK punctuation edge cases like [b]中文：[/b]正文 or [b]/[/b]：说明).
func parseBBCodeToDocument(src string) *vmarkdown.Document {
	return parseBBCodeToDocumentForLang(src, uilang.Current())
}

func parseBBCodeToDocumentForLang(src string, lang uilang.Lang) *vmarkdown.Document {
	doc := &vmarkdown.Document{}
	if src == "" {
		return doc
	}
	norm := strings.ReplaceAll(src, "\r\n", "\n")
	norm = strings.ReplaceAll(norm, "\r", "\n")

	p := &bbParser{
		doc:    doc,
		tokens: tokenizeBBCode(norm),
		lang:   lang,
	}
	p.parse()
	return doc
}

// detectBBCodeWarnings flags BBCode tags that Steam Workshop descriptions
// disable ([color]) or render inconsistently ([hr]) outside [noparse].
func detectBBCodeWarnings(src string, lang uilang.Lang) string {
	if src == "" {
		return ""
	}
	tokens := tokenizeBBCode(src)
	inNoParse := false
	hasColor := false
	hasHR := false
	for _, tok := range tokens {
		if tok.kind != bbTag {
			continue
		}
		if tok.name == "noparse" {
			inNoParse = !tok.closing
			continue
		}
		if inNoParse {
			continue
		}
		if tok.name == "color" && !tok.closing {
			hasColor = true
		}
		if tok.name == "hr" && !tok.closing {
			hasHR = true
		}
	}
	if !hasColor && !hasHR {
		return ""
	}
	var parts []string
	if hasColor {
		parts = append(parts, uilang.PickFor(lang,
			"[color] 已被 Steam 官方禁用",
			"[color] is disabled by Steam",
		))
	}
	if hasHR {
		parts = append(parts, uilang.PickFor(lang,
			"[hr] 在工坊描述中表现不稳定，建议改用空行或 [h1]/[h2] 分段",
			"[hr] is inconsistent in Workshop descriptions; prefer blank lines or [h1]/[h2]",
		))
	}
	return uilang.PickFor(lang, "BBCode 兼容提示：", "BBCode note: ") + strings.Join(parts, uilang.PickFor(lang, "；", "; "))
}

type bbParser struct {
	doc        *vmarkdown.Document
	tokens     []bbToken
	pos        int
	quoteDepth int
	lists      []listCtx
	lang       uilang.Lang

	// Active inline state
	boldCount    int
	italicCount  int
	strikeCount  int
	underCount   int
	spoilerCount int
	linkStack    []string

	// Current buffered inline spans
	spans []vmarkdown.Span

	// Pending list item state
	inListItem    bool
	itemOrdered   bool
	itemNumber    int
	itemListDepth int
}

func (p *bbParser) curStyle() vmarkdown.Style {
	var s vmarkdown.Style
	if p.boldCount > 0 {
		s |= vmarkdown.Bold
	}
	if p.italicCount > 0 || p.spoilerCount > 0 {
		s |= vmarkdown.Italic
	}
	if p.strikeCount > 0 {
		s |= vmarkdown.Strike
	}
	return s
}

func (p *bbParser) curLink() string {
	if len(p.linkStack) == 0 {
		return ""
	}
	return p.linkStack[len(p.linkStack)-1]
}

func (p *bbParser) pushText(text string) {
	if text == "" {
		return
	}
	st := p.curStyle()
	lnk := p.curLink()
	if n := len(p.spans); n > 0 && p.spans[n-1].Style == st && p.spans[n-1].Link == lnk && p.spans[n-1].Text != vmarkdown.Newline && text != vmarkdown.Newline {
		p.spans[n-1].Text += text
		return
	}
	p.spans = append(p.spans, vmarkdown.Span{
		Text:  text,
		Style: st,
		Link:  lnk,
	})
}

func (p *bbParser) pushStyledText(text string, style vmarkdown.Style, link string) {
	if text == "" {
		return
	}
	p.spans = append(p.spans, vmarkdown.Span{
		Text:  text,
		Style: style,
		Link:  link,
	})
}

func (p *bbParser) trimEdgeNewlines(spans []vmarkdown.Span) []vmarkdown.Span {
	for len(spans) > 0 && (spans[0].Text == vmarkdown.Newline || strings.TrimSpace(spans[0].Text) == "") {
		if spans[0].Text == vmarkdown.Newline {
			spans = spans[1:]
		} else {
			break
		}
	}
	for len(spans) > 0 && spans[len(spans)-1].Text == vmarkdown.Newline {
		spans = spans[:len(spans)-1]
	}
	return spans
}

func (p *bbParser) hasVisibleText(spans []vmarkdown.Span) bool {
	for _, sp := range spans {
		if sp.Text != vmarkdown.Newline && strings.TrimSpace(sp.Text) != "" {
			return true
		}
	}
	return false
}

func (p *bbParser) flushBlock() {
	spans := p.trimEdgeNewlines(p.spans)
	p.spans = nil
	if p.inListItem {
		p.inListItem = false
		if p.hasVisibleText(spans) {
			num := 0
			if p.itemOrdered {
				num = p.itemNumber
			}
			p.doc.AppendItem(p.quoteDepth, p.itemListDepth, num, cloneSpans(spans))
		}
		return
	}
	if !p.hasVisibleText(spans) {
		return
	}
	// Split on double-newline inside buffered spans into separate paragraphs.
	var para []vmarkdown.Span
	nlRun := 0
	for _, sp := range spans {
		if sp.Text == vmarkdown.Newline {
			nlRun++
			if nlRun >= 2 {
				trimmed := p.trimEdgeNewlines(para)
				if p.hasVisibleText(trimmed) {
					p.doc.AppendParagraph(p.quoteDepth, 0, cloneSpans(trimmed))
				}
				para = nil
				nlRun = 0
			} else {
				para = append(para, sp)
			}
			continue
		}
		nlRun = 0
		para = append(para, sp)
	}
	trimmed := p.trimEdgeNewlines(para)
	if p.hasVisibleText(trimmed) {
		p.doc.AppendParagraph(p.quoteDepth, 0, cloneSpans(trimmed))
	}
}

func cloneSpans(in []vmarkdown.Span) []vmarkdown.Span {
	out := make([]vmarkdown.Span, len(in))
	copy(out, in)
	return out
}

func (p *bbParser) consumeTextWithNewlines(s string) {
	parts := strings.Split(s, "\n")
	for i, part := range parts {
		if part != "" {
			p.pushText(part)
		}
		if i+1 < len(parts) {
			p.spans = append(p.spans, vmarkdown.Span{Text: vmarkdown.Newline})
		}
	}
}

func (p *bbParser) readRawUntil(closeTag string) (string, bool) {
	var b strings.Builder
	save := p.pos
	for p.pos < len(p.tokens) {
		tok := p.tokens[p.pos]
		p.pos++
		if tok.kind == bbTag && tok.closing && tok.name == closeTag {
			return b.String(), true
		}
		b.WriteString(tok.text)
	}
	p.pos = save
	return "", false
}

func (p *bbParser) parseHeading(tagName string, level int) {
	p.flushBlock()
	savedBold, savedItalic, savedStrike := p.boldCount, p.italicCount, p.strikeCount
	savedLinkLen := len(p.linkStack)
	var hSpans []vmarkdown.Span
	savedSpans := p.spans
	p.spans = nil

	for p.pos < len(p.tokens) {
		tok := p.tokens[p.pos]
		p.pos++
		if tok.kind == bbTag && tok.closing && tok.name == tagName {
			break
		}
		if tok.kind == bbTag {
			p.applyInlineTag(tok)
			continue
		}
		parts := strings.Split(tok.text, "\n")
		for i, part := range parts {
			if i > 0 && part != "" {
				p.pushText(" ")
			}
			if part != "" {
				p.pushText(part)
			}
		}
	}
	hSpans = p.spans
	p.spans = savedSpans
	p.boldCount, p.italicCount, p.strikeCount = savedBold, savedItalic, savedStrike
	p.linkStack = p.linkStack[:savedLinkLen]

	if p.hasVisibleText(hSpans) {
		p.doc.AppendHeading(p.quoteDepth, level, cloneSpans(hSpans))
	}
}

func (p *bbParser) parseTable() {
	p.flushBlock()
	var rows [][]vmarkdown.TableCell
	maxCols := 0
	var curRow []vmarkdown.TableCell
	inCell := false
	isHeader := false
	savedSpans := p.spans
	p.spans = nil

	finishCell := func() {
		if !inCell {
			return
		}
		cellSpans := cloneSpans(p.trimEdgeNewlines(p.spans))
		p.spans = nil
		if isHeader {
			for i := range cellSpans {
				cellSpans[i].Style |= vmarkdown.Bold
			}
		}
		curRow = append(curRow, vmarkdown.TableCell{
			Spans: cellSpans,
		})
		inCell = false
		isHeader = false
	}
	finishRow := func() {
		finishCell()
		if len(curRow) > 0 {
			if len(curRow) > maxCols {
				maxCols = len(curRow)
			}
			rows = append(rows, curRow)
			curRow = nil
		}
	}

	for p.pos < len(p.tokens) {
		tok := p.tokens[p.pos]
		p.pos++
		if tok.kind == bbTag {
			if tok.closing && tok.name == "table" {
				break
			}
			switch tok.name {
			case "tr":
				if tok.closing {
					finishRow()
				} else {
					finishRow()
				}
			case "th":
				if tok.closing {
					finishCell()
				} else {
					finishCell()
					inCell = true
					isHeader = true
				}
			case "td":
				if tok.closing {
					finishCell()
				} else {
					finishCell()
					inCell = true
					isHeader = false
				}
			default:
				if inCell {
					p.applyInlineTag(tok)
				}
			}
			continue
		}
		if inCell {
			p.consumeTextWithNewlines(tok.text)
		}
	}
	finishRow()
	p.spans = savedSpans

	if maxCols > 0 && len(rows) > 0 {
		for i := range rows {
			for len(rows[i]) < maxCols {
				rows[i] = append(rows[i], vmarkdown.TableCell{})
			}
		}
		p.doc.AppendTable(p.quoteDepth, maxCols, rows)
	}
}

func (p *bbParser) applyInlineTag(tok bbToken) {
	switch tok.name {
	case "b":
		if tok.closing {
			if p.boldCount > 0 {
				p.boldCount--
			}
		} else {
			p.boldCount++
		}
	case "i":
		if tok.closing {
			if p.italicCount > 0 {
				p.italicCount--
			}
		} else {
			p.italicCount++
		}
	case "strike":
		if tok.closing {
			if p.strikeCount > 0 {
				p.strikeCount--
			}
		} else {
			p.strikeCount++
		}
	case "u":
		if tok.closing {
			if p.underCount > 0 {
				p.underCount--
			}
		} else {
			p.underCount++
		}
	case "spoiler":
		if tok.closing {
			if p.spoilerCount > 0 {
				p.spoilerCount--
			}
		} else {
			p.spoilerCount++
			p.pushStyledText(uilang.PickFor(p.lang, "[剧透] ", "[Spoiler] "), p.curStyle(), p.curLink())
		}
	case "url":
		if tok.closing {
			if len(p.linkStack) > 0 {
				p.linkStack = p.linkStack[:len(p.linkStack)-1]
			}
		} else if tok.attr != "" {
			dest := tok.attr
			if vmarkdown.SafeLink(dest) {
				p.linkStack = append(p.linkStack, dest)
			} else {
				p.linkStack = append(p.linkStack, "")
			}
		} else {
			// [url]https://...[/url]
			if raw, ok := p.readRawUntil("url"); ok {
				dest := strings.TrimSpace(raw)
				if vmarkdown.SafeLink(dest) {
					p.pushStyledText(dest, p.curStyle(), dest)
				} else {
					p.pushText(dest)
				}
			} else {
				p.pushText(tok.text)
			}
		}
	case "img":
		if !tok.closing {
			if raw, ok := p.readRawUntil("img"); ok {
				dest := strings.TrimSpace(raw)
				if vmarkdown.SafeLink(dest) {
					p.pushStyledText(uilang.PickFor(p.lang, "[图片] ", "[Image] ")+dest, p.curStyle(), dest)
				} else {
					p.pushText(dest)
				}
			} else {
				p.pushText(tok.text)
			}
		}
	case "noparse":
		if !tok.closing {
			if raw, ok := p.readRawUntil("noparse"); ok {
				p.consumeTextWithNewlines(raw)
			} else {
				p.pushText(tok.text)
			}
		}
	case "code":
		if !tok.closing {
			if raw, ok := p.readRawUntil("code"); ok {
				if strings.Contains(raw, "\n") {
					p.flushBlock()
					body := strings.Trim(raw, "\n")
					p.doc.AppendCode(p.quoteDepth, "", body)
				} else {
					p.pushStyledText(raw, p.curStyle()|vmarkdown.Mono, p.curLink())
				}
			} else {
				p.pushText(tok.text)
			}
		}
	default:
		// Unknown tags stay visible so users do not silently lose literal text like [v1.0].
		p.pushText(tok.text)
	}
}

func (p *bbParser) parse() {
	for p.pos < len(p.tokens) {
		tok := p.tokens[p.pos]
		p.pos++
		if tok.kind == bbText {
			p.consumeTextWithNewlines(tok.text)
			continue
		}

		switch tok.name {
		case "h1":
			if !tok.closing {
				p.parseHeading("h1", 1)
			}
		case "h2":
			if !tok.closing {
				p.parseHeading("h2", 2)
			}
		case "h3":
			if !tok.closing {
				p.parseHeading("h3", 3)
			}
		case "list":
			p.flushBlock()
			if tok.closing {
				if len(p.lists) > 0 {
					p.lists = p.lists[:len(p.lists)-1]
				}
			} else {
				p.lists = append(p.lists, listCtx{ordered: false, nextNum: 1})
			}
		case "olist":
			p.flushBlock()
			if tok.closing {
				if len(p.lists) > 0 {
					p.lists = p.lists[:len(p.lists)-1]
				}
			} else {
				p.lists = append(p.lists, listCtx{ordered: true, nextNum: 1})
			}
		case "*":
			if tok.closing {
				if p.inListItem {
					p.flushBlock()
				}
				continue
			}
			p.flushBlock()
			if len(p.lists) == 0 {
				p.pushText("• ")
				continue
			}
			top := &p.lists[len(p.lists)-1]
			p.inListItem = true
			p.itemOrdered = top.ordered
			p.itemNumber = top.nextNum
			p.itemListDepth = len(p.lists) - 1
			if top.ordered {
				top.nextNum++
			}
		case "quote":
			p.flushBlock()
			if tok.closing {
				if p.quoteDepth > 0 {
					p.quoteDepth--
				}
			} else {
				p.quoteDepth++
				if tok.attr != "" {
					p.pushStyledText(tok.attr+":", vmarkdown.Bold, "")
					p.spans = append(p.spans, vmarkdown.Span{Text: vmarkdown.Newline})
				}
			}
		case "hr":
			p.flushBlock()
			if !tok.closing {
				p.doc.AppendRule(p.quoteDepth)
			}
		case "table":
			if !tok.closing {
				p.parseTable()
			}
		default:
			p.applyInlineTag(tok)
		}
	}
	p.flushBlock()
}

var knownBBTags = map[string]bool{
	"h1": true, "h2": true, "h3": true,
	"b": true, "i": true, "u": true, "strike": true,
	"list": true, "olist": true, "*": true,
	"url": true, "img": true, "code": true, "quote": true,
	"hr": true, "noparse": true, "spoiler": true, "color": true,
	"table": true, "tr": true, "th": true, "td": true,
}

func tokenizeBBCode(src string) []bbToken {
	var tokens []bbToken
	plainStart := 0
	i := 0
	for i < len(src) {
		if src[i] != '[' {
			i++
			continue
		}
		end := strings.IndexByte(src[i:], ']')
		if end < 0 {
			break
		}
		endIdx := i + end
		rawInner := src[i+1 : endIdx]
		if tok, ok := parseBBTag(rawInner, src[i:endIdx+1]); ok {
			if i > plainStart {
				tokens = append(tokens, bbToken{kind: bbText, text: src[plainStart:i]})
			}
			tokens = append(tokens, tok)
			i = endIdx + 1
			plainStart = i
			continue
		}
		i++
	}
	if plainStart < len(src) {
		tokens = append(tokens, bbToken{kind: bbText, text: src[plainStart:]})
	}
	return tokens
}

func parseBBTag(inner, full string) (bbToken, bool) {
	if inner == "" {
		return bbToken{}, false
	}
	closing := false
	s := inner
	if strings.HasPrefix(s, "/") {
		closing = true
		s = s[1:]
	}
	var name, attr string
	if eq := strings.IndexByte(s, '='); eq >= 0 && !closing {
		name = strings.ToLower(strings.TrimSpace(s[:eq]))
		attr = strings.TrimSpace(s[eq+1:])
		attr = strings.Trim(attr, `"'`)
	} else {
		name = strings.ToLower(strings.TrimSpace(s))
	}
	if !knownBBTags[name] {
		return bbToken{}, false
	}
	return bbToken{
		kind:    bbTag,
		text:    full,
		closing: closing,
		name:    name,
		attr:    attr,
	}, true
}
