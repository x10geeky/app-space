package engine

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

type yamlKind int

const (
	yamlNull yamlKind = iota
	yamlScalar
	yamlSeq
	yamlMap
)

type yamlEntry struct {
	Key   string
	Value *yamlNode
}

type yamlNode struct {
	Kind   yamlKind
	Scalar string
	Quoted bool
	Seq    []*yamlNode
	Map    []yamlEntry
	Line   int
}

func (n *yamlNode) get(key string) (*yamlNode, bool) {
	if n == nil || n.Kind != yamlMap {
		return nil, false
	}
	for _, entry := range n.Map {
		if entry.Key == key {
			return entry.Value, true
		}
	}
	return nil, false
}

func (n *yamlNode) asString() (string, bool) {
	if n == nil {
		return "", false
	}
	switch n.Kind {
	case yamlScalar:
		return n.Scalar, true
	case yamlNull:
		return "", true
	default:
		return "", false
	}
}

func (n *yamlNode) asBool() (bool, bool) {
	if n == nil || n.Kind != yamlScalar {
		return false, false
	}
	switch strings.ToLower(strings.TrimSpace(n.Scalar)) {
	case "true", "yes", "on":
		return true, true
	case "false", "no", "off":
		return false, true
	default:
		return false, false
	}
}

func (n *yamlNode) asInt() (int, bool) {
	if n == nil || n.Kind != yamlScalar {
		return 0, false
	}
	v, err := strconv.Atoi(strings.TrimSpace(n.Scalar))
	if err != nil {
		return 0, false
	}
	return v, true
}

type yamlLine struct {
	num     int
	indent  int
	content string // trimmed of leading indent and trailing comment/whitespace
	raw     string // original line without trailing \r
}

func parseYAML(input string) (*yamlNode, error) {
	lines, err := preprocessYAML(input)
	if err != nil {
		return nil, err
	}
	if len(lines) == 0 {
		return nil, errors.New("YAML input is empty")
	}

	anchors := make(map[string]*yamlNode)
	root, nextIdx, err := parseYAMLBlock(lines, 0, lines[0].indent, anchors)
	if err != nil {
		return nil, err
	}
	if nextIdx < len(lines) {
		return nil, fmt.Errorf("line %d: unexpected trailing content %q", lines[nextIdx].num, lines[nextIdx].content)
	}
	return root, nil
}

func preprocessYAML(input string) ([]yamlLine, error) {
	normalized := strings.ReplaceAll(input, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")
	rawLines := strings.Split(normalized, "\n")

	out := make([]yamlLine, 0, len(rawLines))
	for i, raw := range rawLines {
		lineNum := i + 1
		indent := 0
		for j := 0; j < len(raw); j++ {
			ch := raw[j]
			if ch == ' ' {
				indent++
			} else if ch == '\t' {
				return nil, fmt.Errorf("line %d: tabs are not allowed in YAML indentation", lineNum)
			} else {
				break
			}
		}

		rest := raw[indent:]
		stripped := stripYAMLComment(rest)
		trimmed := strings.TrimRight(stripped, " \t")
		if trimmed == "" {
			continue
		}
		if indent == 0 && (trimmed == "---" || trimmed == "...") {
			continue
		}
		out = append(out, yamlLine{
			num:     lineNum,
			indent:  indent,
			content: trimmed,
			raw:     raw,
		})
	}
	return out, nil
}

func stripYAMLComment(s string) string {
	inSingle := false
	inDouble := false
	escaped := false

	for i := 0; i < len(s); i++ {
		ch := s[i]
		if inSingle {
			if ch == '\'' {
				if i+1 < len(s) && s[i+1] == '\'' {
					i++
					continue
				}
				inSingle = false
			}
			continue
		}
		if inDouble {
			if escaped {
				escaped = false
				continue
			}
			if ch == '\\' {
				escaped = true
				continue
			}
			if ch == '"' {
				inDouble = false
			}
			continue
		}

		if ch == '\'' {
			inSingle = true
			continue
		}
		if ch == '"' {
			inDouble = true
			continue
		}
		if ch == '#' && (i == 0 || s[i-1] == ' ' || s[i-1] == '\t') {
			return s[:i]
		}
	}
	return s
}

func parseYAMLBlock(lines []yamlLine, idx int, expectedIndent int, anchors map[string]*yamlNode) (*yamlNode, int, error) {
	if idx >= len(lines) {
		return &yamlNode{Kind: yamlNull}, idx, nil
	}
	line := lines[idx]
	if isSequenceLine(line.content) {
		return parseYAMLSeq(lines, idx, expectedIndent, anchors)
	}
	if _, _, ok := splitYAMLMapEntry(line.content); ok {
		return parseYAMLMap(lines, idx, expectedIndent, anchors)
	}
	if strings.HasPrefix(line.content, "{") || strings.HasPrefix(line.content, "[") {
		return parseYAMLFlowValue(lines, idx, anchors)
	}
	return nil, idx, fmt.Errorf("line %d: expected YAML mapping or sequence, got %q", line.num, line.content)
}

func parseYAMLMap(lines []yamlLine, idx int, mapIndent int, anchors map[string]*yamlNode) (*yamlNode, int, error) {
	node := &yamlNode{
		Kind: yamlMap,
		Line: lines[idx].num,
	}
	seenKeys := make(map[string]bool)

	for idx < len(lines) {
		line := lines[idx]
		if line.indent < mapIndent {
			break
		}
		if line.indent > mapIndent {
			return nil, idx, fmt.Errorf("line %d: unexpected indentation %d (expected %d)", line.num, line.indent, mapIndent)
		}
		if isSequenceLine(line.content) {
			break
		}

		rawKey, rawVal, ok := splitYAMLMapEntry(line.content)
		if !ok {
			return nil, idx, fmt.Errorf("line %d: invalid YAML mapping entry %q", line.num, line.content)
		}

		key, _, err := parseYAMLScalar(rawKey, line.num)
		if err != nil {
			return nil, idx, fmt.Errorf("line %d: invalid mapping key: %w", line.num, err)
		}

		if key != "<<" && seenKeys[key] {
			return nil, idx, fmt.Errorf("line %d: duplicate mapping key %q", line.num, key)
		}
		seenKeys[key] = true

		valTrim := strings.TrimSpace(rawVal)
		var valNode *yamlNode

		if valTrim == "" {
			if idx+1 < len(lines) {
				next := lines[idx+1]
				if next.indent > mapIndent {
					valNode, idx, err = parseYAMLBlock(lines, idx+1, next.indent, anchors)
					if err != nil {
						return nil, idx, err
					}
				} else if next.indent == mapIndent && isSequenceLine(next.content) {
					valNode, idx, err = parseYAMLSeq(lines, idx+1, mapIndent, anchors)
					if err != nil {
						return nil, idx, err
					}
				} else {
					valNode = &yamlNode{Kind: yamlNull, Line: line.num}
					idx++
				}
			} else {
				valNode = &yamlNode{Kind: yamlNull, Line: line.num}
				idx++
			}
		} else {
			valNode, idx, err = parseYAMLValue(lines, idx, mapIndent, valTrim, anchors)
			if err != nil {
				return nil, idx, err
			}
		}

		if key == "<<" {
			mergeYAMLMapEntries(node, valNode, seenKeys)
			continue
		}

		node.Map = append(node.Map, yamlEntry{Key: key, Value: valNode})
	}

	return node, idx, nil
}

func mergeYAMLMapEntries(dst *yamlNode, src *yamlNode, seenKeys map[string]bool) {
	if src == nil {
		return
	}
	switch src.Kind {
	case yamlMap:
		for _, entry := range src.Map {
			if !seenKeys[entry.Key] {
				seenKeys[entry.Key] = true
				dst.Map = append(dst.Map, yamlEntry{Key: entry.Key, Value: cloneYAMLNode(entry.Value)})
			}
		}
	case yamlSeq:
		for _, item := range src.Seq {
			mergeYAMLMapEntries(dst, item, seenKeys)
		}
	}
}

func parseYAMLSeq(lines []yamlLine, idx int, seqIndent int, anchors map[string]*yamlNode) (*yamlNode, int, error) {
	node := &yamlNode{
		Kind: yamlSeq,
		Line: lines[idx].num,
	}

	for idx < len(lines) {
		line := lines[idx]
		if line.indent < seqIndent {
			break
		}
		if line.indent > seqIndent {
			return nil, idx, fmt.Errorf("line %d: unexpected indentation %d in sequence (expected %d)", line.num, line.indent, seqIndent)
		}
		if !isSequenceLine(line.content) {
			break
		}

		afterDash, offset := trimDashPrefix(line.content)
		if afterDash == "" {
			if idx+1 < len(lines) && lines[idx+1].indent > seqIndent {
				child, nextIdx, err := parseYAMLBlock(lines, idx+1, lines[idx+1].indent, anchors)
				if err != nil {
					return nil, nextIdx, err
				}
				node.Seq = append(node.Seq, child)
				idx = nextIdx
			} else {
				node.Seq = append(node.Seq, &yamlNode{Kind: yamlNull, Line: line.num})
				idx++
			}
			continue
		}

		itemCol := seqIndent + offset
		if isSequenceLine(afterDash) {
			// Nested sequence on the same line: "- - foo"
			subLines := append([]yamlLine(nil), lines...)
			subLines[idx].indent = itemCol
			subLines[idx].content = afterDash
			child, nextIdx, err := parseYAMLSeq(subLines, idx, itemCol, anchors)
			if err != nil {
				return nil, nextIdx, err
			}
			node.Seq = append(node.Seq, child)
			idx = nextIdx
			continue
		}

		if _, _, isMap := splitYAMLMapEntry(afterDash); isMap {
			subLines := make([]yamlLine, len(lines))
			copy(subLines, lines)
			subLines[idx].indent = itemCol
			subLines[idx].content = afterDash
			child, nextIdx, err := parseYAMLMap(subLines, idx, itemCol, anchors)
			if err != nil {
				return nil, nextIdx, err
			}
			node.Seq = append(node.Seq, child)
			idx = nextIdx
			continue
		}

		itemNode, nextIdx, err := parseYAMLValue(lines, idx, seqIndent, afterDash, anchors)
		if err != nil {
			return nil, nextIdx, err
		}
		node.Seq = append(node.Seq, itemNode)
		idx = nextIdx
	}

	return node, idx, nil
}

func parseYAMLValue(lines []yamlLine, idx int, parentIndent int, rawVal string, anchors map[string]*yamlNode) (*yamlNode, int, error) {
	line := lines[idx]
	val := strings.TrimSpace(rawVal)

	// Handle anchor definition (&name ...)
	anchorName := ""
	if strings.HasPrefix(val, "&") {
		sp := strings.IndexAny(val, " \t")
		if sp == -1 {
			anchorName = val[1:]
			if anchorName == "" {
				return nil, idx, fmt.Errorf("line %d: empty YAML anchor name", line.num)
			}
			if idx+1 < len(lines) && lines[idx+1].indent > parentIndent {
				child, nextIdx, err := parseYAMLBlock(lines, idx+1, lines[idx+1].indent, anchors)
				if err != nil {
					return nil, nextIdx, err
				}
				anchors[anchorName] = child
				return child, nextIdx, nil
			}
			n := &yamlNode{Kind: yamlNull, Line: line.num}
			anchors[anchorName] = n
			return n, idx + 1, nil
		}
		anchorName = val[1:sp]
		val = strings.TrimSpace(val[sp+1:])
	}

	// Handle alias (*name)
	if strings.HasPrefix(val, "*") {
		alias := strings.TrimSpace(val[1:])
		target, ok := anchors[alias]
		if !ok {
			return nil, idx, fmt.Errorf("line %d: undefined YAML alias *%s", line.num, alias)
		}
		return cloneYAMLNode(target), idx + 1, nil
	}

	// Handle block scalars (| or >)
	if isBlockScalarHeader(val) {
		node, nextIdx, err := parseYAMLBlockScalar(lines, idx, parentIndent, val)
		if err != nil {
			return nil, nextIdx, err
		}
		if anchorName != "" {
			anchors[anchorName] = node
		}
		return node, nextIdx, nil
	}

	// Handle flow sequences/maps ([...] or {...})
	if strings.HasPrefix(val, "[") || strings.HasPrefix(val, "{") {
		node, nextIdx, err := parseYAMLFlowFromLine(lines, idx, val, anchors)
		if err != nil {
			return nil, nextIdx, err
		}
		if anchorName != "" {
			anchors[anchorName] = node
		}
		return node, nextIdx, nil
	}

	// Regular scalar
	s, quoted, err := parseYAMLScalar(val, line.num)
	if err != nil {
		return nil, idx, err
	}
	var node *yamlNode
	if !quoted && (s == "~" || strings.EqualFold(s, "null")) {
		node = &yamlNode{Kind: yamlNull, Line: line.num}
	} else {
		node = &yamlNode{Kind: yamlScalar, Scalar: s, Quoted: quoted, Line: line.num}
	}
	if anchorName != "" {
		anchors[anchorName] = node
	}
	return node, idx + 1, nil
}

func isBlockScalarHeader(val string) bool {
	if val == "" || (val[0] != '|' && val[0] != '>') {
		return false
	}
	rest := val[1:]
	for i := 0; i < len(rest); i++ {
		c := rest[i]
		if c == '-' || c == '+' || (c >= '1' && c <= '9') {
			continue
		}
		return false
	}
	return true
}

func parseYAMLBlockScalar(lines []yamlLine, idx int, parentIndent int, header string) (*yamlNode, int, error) {
	folded := header[0] == '>'
	chomping := "clip"
	if strings.ContainsRune(header[1:], '-') {
		chomping = "strip"
	} else if strings.ContainsRune(header[1:], '+') {
		chomping = "keep"
	}

	startLineNum := lines[idx].num
	nextIdx := idx + 1
	if nextIdx >= len(lines) || lines[nextIdx].indent <= parentIndent {
		return &yamlNode{Kind: yamlScalar, Scalar: "", Quoted: true, Line: startLineNum}, nextIdx, nil
	}

	blockIndent := lines[nextIdx].indent
	var collected []string
	prevLineNum := startLineNum

	for nextIdx < len(lines) {
		l := lines[nextIdx]
		if l.indent < blockIndent {
			break
		}
		// Preserve blank lines between collected lines.
		for gap := prevLineNum + 1; gap < l.num; gap++ {
			if len(collected) > 0 {
				collected = append(collected, "")
			}
		}
		text := strings.TrimPrefix(l.raw, strings.Repeat(" ", blockIndent))
		collected = append(collected, text)
		prevLineNum = l.num
		nextIdx++
	}

	var result string
	if folded {
		result = strings.Join(collected, " ")
	} else {
		result = strings.Join(collected, "\n")
	}
	if chomping == "clip" || chomping == "keep" {
		if result != "" {
			result += "\n"
		}
	}
	return &yamlNode{Kind: yamlScalar, Scalar: result, Quoted: true, Line: startLineNum}, nextIdx, nil
}

func parseYAMLFlowValue(lines []yamlLine, idx int, anchors map[string]*yamlNode) (*yamlNode, int, error) {
	return parseYAMLFlowFromLine(lines, idx, lines[idx].content, anchors)
}

func parseYAMLFlowFromLine(lines []yamlLine, idx int, firstChunk string, anchors map[string]*yamlNode) (*yamlNode, int, error) {
	startLine := lines[idx].num
	var buf strings.Builder
	buf.WriteString(firstChunk)

	curIdx := idx
	for !isFlowBalanced(buf.String()) {
		curIdx++
		if curIdx >= len(lines) {
			return nil, idx, fmt.Errorf("line %d: unclosed flow collection", startLine)
		}
		buf.WriteByte(' ')
		buf.WriteString(lines[curIdx].content)
	}

	parser := &flowParser{
		src:     buf.String(),
		line:    startLine,
		anchors: anchors,
	}
	node, err := parser.parseValue()
	if err != nil {
		return nil, idx, err
	}
	parser.skipSpace()
	if parser.pos < len(parser.src) {
		return nil, idx, fmt.Errorf("line %d: unexpected trailing characters in flow collection: %q", startLine, parser.src[parser.pos:])
	}
	return node, curIdx + 1, nil
}

func isFlowBalanced(s string) bool {
	depth := 0
	inSingle := false
	inDouble := false
	escaped := false

	for i := 0; i < len(s); i++ {
		ch := s[i]
		if inSingle {
			if ch == '\'' {
				if i+1 < len(s) && s[i+1] == '\'' {
					i++
					continue
				}
				inSingle = false
			}
			continue
		}
		if inDouble {
			if escaped {
				escaped = false
				continue
			}
			if ch == '\\' {
				escaped = true
				continue
			}
			if ch == '"' {
				inDouble = false
			}
			continue
		}
		switch ch {
		case '\'':
			inSingle = true
		case '"':
			inDouble = true
		case '[', '{':
			depth++
		case ']', '}':
			depth--
			if depth <= 0 {
				return true
			}
		}
	}
	return depth == 0
}

type flowParser struct {
	src     string
	pos     int
	line    int
	anchors map[string]*yamlNode
}

func (p *flowParser) skipSpace() {
	for p.pos < len(p.src) {
		c := p.src[p.pos]
		if c == ' ' || c == '\t' || c == '\n' {
			p.pos++
		} else {
			break
		}
	}
}

func (p *flowParser) parseValue() (*yamlNode, error) {
	p.skipSpace()
	if p.pos >= len(p.src) {
		return nil, fmt.Errorf("line %d: unexpected end of flow expression", p.line)
	}

	switch p.src[p.pos] {
	case '[':
		return p.parseSeq()
	case '{':
		return p.parseMap()
	case '\'':
		s, err := p.parseSingleQuoted()
		if err != nil {
			return nil, err
		}
		return &yamlNode{Kind: yamlScalar, Scalar: s, Quoted: true, Line: p.line}, nil
	case '"':
		s, err := p.parseDoubleQuoted()
		if err != nil {
			return nil, err
		}
		return &yamlNode{Kind: yamlScalar, Scalar: s, Quoted: true, Line: p.line}, nil
	case '*':
		p.pos++
		start := p.pos
		for p.pos < len(p.src) && !strings.ContainsRune(",]} \t\n", rune(p.src[p.pos])) {
			p.pos++
		}
		alias := p.src[start:p.pos]
		target, ok := p.anchors[alias]
		if !ok {
			return nil, fmt.Errorf("line %d: undefined YAML alias *%s", p.line, alias)
		}
		return cloneYAMLNode(target), nil
	default:
		return p.parsePlainScalar(false)
	}
}

func (p *flowParser) parseSeq() (*yamlNode, error) {
	p.pos++ // skip '['
	node := &yamlNode{Kind: yamlSeq, Line: p.line}
	for {
		p.skipSpace()
		if p.pos >= len(p.src) {
			return nil, fmt.Errorf("line %d: unclosed '[' in flow sequence", p.line)
		}
		if p.src[p.pos] == ']' {
			p.pos++
			return node, nil
		}
		val, err := p.parseValue()
		if err != nil {
			return nil, err
		}
		node.Seq = append(node.Seq, val)
		p.skipSpace()
		if p.pos >= len(p.src) {
			return nil, fmt.Errorf("line %d: unclosed '[' in flow sequence", p.line)
		}
		if p.src[p.pos] == ',' {
			p.pos++
			continue
		}
		if p.src[p.pos] == ']' {
			p.pos++
			return node, nil
		}
		return nil, fmt.Errorf("line %d: expected ',' or ']' in flow sequence near %q", p.line, p.src[p.pos:])
	}
}

func (p *flowParser) parseMap() (*yamlNode, error) {
	p.pos++ // skip '{'
	node := &yamlNode{Kind: yamlMap, Line: p.line}
	seen := make(map[string]bool)

	for {
		p.skipSpace()
		if p.pos >= len(p.src) {
			return nil, fmt.Errorf("line %d: unclosed '{' in flow mapping", p.line)
		}
		if p.src[p.pos] == '}' {
			p.pos++
			return node, nil
		}

		var key string
		switch p.src[p.pos] {
		case '\'':
			s, err := p.parseSingleQuoted()
			if err != nil {
				return nil, err
			}
			key = s
		case '"':
			s, err := p.parseDoubleQuoted()
			if err != nil {
				return nil, err
			}
			key = s
		default:
			kNode, err := p.parsePlainScalar(true)
			if err != nil {
				return nil, err
			}
			key = kNode.Scalar
		}

		p.skipSpace()
		if p.pos >= len(p.src) || p.src[p.pos] != ':' {
			return nil, fmt.Errorf("line %d: expected ':' after key %q in flow mapping", p.line, key)
		}
		p.pos++ // skip ':'
		p.skipSpace()

		var val *yamlNode
		if p.pos < len(p.src) && (p.src[p.pos] == ',' || p.src[p.pos] == '}') {
			val = &yamlNode{Kind: yamlNull, Line: p.line}
		} else {
			var err error
			val, err = p.parseValue()
			if err != nil {
				return nil, err
			}
		}

		if seen[key] {
			return nil, fmt.Errorf("line %d: duplicate key %q in flow mapping", p.line, key)
		}
		seen[key] = true
		node.Map = append(node.Map, yamlEntry{Key: key, Value: val})

		p.skipSpace()
		if p.pos >= len(p.src) {
			return nil, fmt.Errorf("line %d: unclosed '{' in flow mapping", p.line)
		}
		if p.src[p.pos] == ',' {
			p.pos++
			continue
		}
		if p.src[p.pos] == '}' {
			p.pos++
			return node, nil
		}
		return nil, fmt.Errorf("line %d: expected ',' or '}' in flow mapping near %q", p.line, p.src[p.pos:])
	}
}

func (p *flowParser) parseSingleQuoted() (string, error) {
	p.pos++ // skip opening '\''
	var b strings.Builder
	for p.pos < len(p.src) {
		ch := p.src[p.pos]
		p.pos++
		if ch == '\'' {
			if p.pos < len(p.src) && p.src[p.pos] == '\'' {
				b.WriteByte('\'')
				p.pos++
				continue
			}
			return b.String(), nil
		}
		b.WriteByte(ch)
	}
	return "", fmt.Errorf("line %d: unclosed single-quoted string", p.line)
}

func (p *flowParser) parseDoubleQuoted() (string, error) {
	start := p.pos
	p.pos++ // skip opening '"'
	escaped := false
	for p.pos < len(p.src) {
		ch := p.src[p.pos]
		p.pos++
		if escaped {
			escaped = false
			continue
		}
		if ch == '\\' {
			escaped = true
			continue
		}
		if ch == '"' {
			return unescapeYAMLDoubleQuoted(p.src[start:p.pos], p.line)
		}
	}
	return "", fmt.Errorf("line %d: unclosed double-quoted string", p.line)
}

func (p *flowParser) parsePlainScalar(stopAtColon bool) (*yamlNode, error) {
	start := p.pos
	for p.pos < len(p.src) {
		ch := p.src[p.pos]
		if ch == ',' || ch == ']' || ch == '}' {
			break
		}
		if stopAtColon && ch == ':' {
			break
		}
		if !stopAtColon && ch == ':' && p.pos+1 < len(p.src) && (p.src[p.pos+1] == ' ' || p.src[p.pos+1] == '\t') {
			break
		}
		p.pos++
	}
	s := strings.TrimSpace(p.src[start:p.pos])
	if s == "" {
		return nil, fmt.Errorf("line %d: unexpected empty scalar in flow collection", p.line)
	}
	if s == "null" || s == "~" {
		return &yamlNode{Kind: yamlNull, Line: p.line}, nil
	}
	return &yamlNode{Kind: yamlScalar, Scalar: s, Line: p.line}, nil
}

func isSequenceLine(content string) bool {
	return content == "-" || strings.HasPrefix(content, "- ")
}

func trimDashPrefix(content string) (string, int) {
	if content == "-" {
		return "", 1
	}
	rest := content[1:]
	spaces := 0
	for spaces < len(rest) && rest[spaces] == ' ' {
		spaces++
	}
	return rest[spaces:], 1 + spaces
}

func splitYAMLMapEntry(content string) (key, val string, ok bool) {
	inSingle := false
	inDouble := false
	escaped := false
	flowDepth := 0

	for i := 0; i < len(content); i++ {
		ch := content[i]
		if inSingle {
			if ch == '\'' {
				if i+1 < len(content) && content[i+1] == '\'' {
					i++
					continue
				}
				inSingle = false
			}
			continue
		}
		if inDouble {
			if escaped {
				escaped = false
				continue
			}
			if ch == '\\' {
				escaped = true
				continue
			}
			if ch == '"' {
				inDouble = false
			}
			continue
		}

		switch ch {
		case '\'':
			inSingle = true
		case '"':
			inDouble = true
		case '[', '{':
			flowDepth++
		case ']', '}':
			if flowDepth > 0 {
				flowDepth--
			}
		case ':':
			if flowDepth == 0 && (i+1 == len(content) || content[i+1] == ' ' || content[i+1] == '\t') {
				k := strings.TrimSpace(content[:i])
				if k == "" {
					return "", "", false
				}
				v := ""
				if i+1 < len(content) {
					v = content[i+1:]
				}
				return k, v, true
			}
		}
	}
	return "", "", false
}

func parseYAMLScalar(raw string, lineNum int) (string, bool, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", false, nil
	}
	if strings.HasPrefix(s, "'") {
		if len(s) < 2 || !strings.HasSuffix(s, "'") {
			return "", true, fmt.Errorf("line %d: unclosed single-quoted scalar", lineNum)
		}
		inner := s[1 : len(s)-1]
		// Verify no lone unescaped single quote inside
		var b strings.Builder
		for i := 0; i < len(inner); i++ {
			if inner[i] == '\'' {
				if i+1 < len(inner) && inner[i+1] == '\'' {
					b.WriteByte('\'')
					i++
					continue
				}
				return "", true, fmt.Errorf("line %d: invalid unescaped single quote in scalar", lineNum)
			}
			b.WriteByte(inner[i])
		}
		return b.String(), true, nil
	}
	if strings.HasPrefix(s, "\"") {
		val, err := unescapeYAMLDoubleQuoted(s, lineNum)
		return val, true, err
	}
	return s, false, nil
}

func unescapeYAMLDoubleQuoted(s string, lineNum int) (string, error) {
	if len(s) < 2 || s[0] != '"' || s[len(s)-1] != '"' {
		return "", fmt.Errorf("line %d: unclosed double-quoted scalar", lineNum)
	}
	inner := s[1 : len(s)-1]
	var b strings.Builder
	for i := 0; i < len(inner); i++ {
		ch := inner[i]
		if ch == '"' {
			return "", fmt.Errorf("line %d: unexpected quote inside double-quoted scalar", lineNum)
		}
		if ch != '\\' {
			b.WriteByte(ch)
			continue
		}
		if i+1 >= len(inner) {
			return "", fmt.Errorf("line %d: trailing backslash in double-quoted scalar", lineNum)
		}
		i++
		switch inner[i] {
		case '\\':
			b.WriteByte('\\')
		case '"':
			b.WriteByte('"')
		case '/':
			b.WriteByte('/')
		case 'n':
			b.WriteByte('\n')
		case 'r':
			b.WriteByte('\r')
		case 't':
			b.WriteByte('\t')
		case '0':
			b.WriteByte(0)
		case ' ':
			b.WriteByte(' ')
		case 'x':
			if i+2 >= len(inner) {
				return "", fmt.Errorf("line %d: invalid \\x escape in double-quoted scalar", lineNum)
			}
			v, err := strconv.ParseUint(inner[i+1:i+3], 16, 8)
			if err != nil {
				return "", fmt.Errorf("line %d: invalid \\x escape: %w", lineNum, err)
			}
			b.WriteByte(byte(v))
			i += 2
		case 'u':
			if i+4 >= len(inner) {
				return "", fmt.Errorf("line %d: invalid \\u escape in double-quoted scalar", lineNum)
			}
			v, err := strconv.ParseUint(inner[i+1:i+5], 16, 16)
			if err != nil {
				return "", fmt.Errorf("line %d: invalid \\u escape: %w", lineNum, err)
			}
			b.WriteRune(rune(v))
			i += 4
		default:
			return "", fmt.Errorf("line %d: unsupported escape sequence \\%c", lineNum, inner[i])
		}
	}
	return b.String(), nil
}

func cloneYAMLNode(n *yamlNode) *yamlNode {
	if n == nil {
		return nil
	}
	cp := &yamlNode{
		Kind:   n.Kind,
		Scalar: n.Scalar,
		Quoted: n.Quoted,
		Line:   n.Line,
	}
	if len(n.Seq) > 0 {
		cp.Seq = make([]*yamlNode, len(n.Seq))
		for i, item := range n.Seq {
			cp.Seq[i] = cloneYAMLNode(item)
		}
	}
	if len(n.Map) > 0 {
		cp.Map = make([]yamlEntry, len(n.Map))
		for i, entry := range n.Map {
			cp.Map[i] = yamlEntry{Key: entry.Key, Value: cloneYAMLNode(entry.Value)}
		}
	}
	return cp
}
