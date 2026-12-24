package workflow

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

var (
	validNodeKeyRe = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_-]{0,63}$`)
	templateVarRe  = regexp.MustCompile(`\{\{\s*([a-zA-Z_][a-zA-Z0-9_.-]*)\s*\}\}`)
)

const (
	maxExprLength = 2048
	maxExprDepth  = 32
)

// ValidateGraph verifies graph structural integrity: unique keys, single start node,
// valid node types/configs, connectivity from start, acyclicity (DAG), and XOR gateway
// default branch + condition expression syntax.
func ValidateGraph(g Graph) ValidationResult {
	res := ValidationResult{}
	addErr := func(msg string) {
		res.Errors = append(res.Errors, msg)
	}

	if len(g.Nodes) == 0 {
		addErr("流程图至少需要包含一个节点")
		return res
	}

	nodeByKey := make(map[string]Node, len(g.Nodes))
	startKeys := make([]string, 0, 1)

	for i, n := range g.Nodes {
		key := strings.TrimSpace(n.Key)
		if key == "" || !validNodeKeyRe.MatchString(key) {
			addErr(fmt.Sprintf("节点[%d] key %q 不合法（需字母开头，仅含字母/数字/_/-）", i, n.Key))
			continue
		}
		if _, dup := nodeByKey[key]; dup {
			addErr(fmt.Sprintf("存在重复的节点 key: %q", key))
			continue
		}
		if !isValidNodeType(n.Type) {
			addErr(fmt.Sprintf("节点 %q 类型 %q 不受支持", key, n.Type))
		}
		nodeByKey[key] = n
		if n.Type == NodeStart {
			startKeys = append(startKeys, key)
		}
		validateNodeConfig(n, addErr)
	}

	if len(startKeys) == 0 {
		addErr("流程图必须包含一个 start 发起节点")
	} else if len(startKeys) > 1 {
		addErr(fmt.Sprintf("流程图只能有一个 start 节点，当前存在多个: %s", strings.Join(startKeys, ", ")))
	}

	outgoing := make(map[string][]Edge, len(g.Nodes))
	incoming := make(map[string][]Edge, len(g.Nodes))
	inDegree := make(map[string]int, len(g.Nodes))
	for k := range nodeByKey {
		inDegree[k] = 0
	}

	for i, e := range g.Edges {
		if _, ok := nodeByKey[e.From]; !ok {
			addErr(fmt.Sprintf("连线[%d] 起点节点 %q 不存在", i, e.From))
			continue
		}
		if _, ok := nodeByKey[e.To]; !ok {
			addErr(fmt.Sprintf("连线[%d] 终点节点 %q 不存在", i, e.To))
			continue
		}
		if e.From == e.To {
			addErr(fmt.Sprintf("连线[%d] 不允许节点 %q 自环", i, e.From))
			continue
		}
		outgoing[e.From] = append(outgoing[e.From], e)
		incoming[e.To] = append(incoming[e.To], e)
		inDegree[e.To]++
	}

	// Start node cannot have incoming edges; end node cannot have outgoing edges.
	for _, sk := range startKeys {
		if len(incoming[sk]) > 0 {
			addErr(fmt.Sprintf("start 节点 %q 不允许存在入边", sk))
		}
	}

	// Validate node-level branching rules and gateway expressions.
	for _, n := range g.Nodes {
		if _, ok := nodeByKey[n.Key]; !ok {
			continue
		}
		outs := outgoing[n.Key]
		switch n.Type {
		case NodeGateway:
			if len(outs) == 0 {
				addErr(fmt.Sprintf("条件网关 %q 至少需要一条出边", n.Key))
				continue
			}
			defaultCount := 0
			for _, e := range outs {
				if e.IsDefault {
					defaultCount++
				} else {
					if strings.TrimSpace(e.Condition) == "" {
						addErr(fmt.Sprintf("条件网关 %q 指向 %q 的非默认分支缺少 condition 表达式", n.Key, e.To))
					} else if err := ParseCondition(e.Condition); err != nil {
						addErr(fmt.Sprintf("条件网关 %q 指向 %q 的条件表达式 %q 无效: %v", n.Key, e.To, e.Condition, err))
					}
				}
			}
			if defaultCount == 0 {
				addErr(fmt.Sprintf("条件网关 %q 必须配置一条默认分支 (is_default: true)", n.Key))
			} else if defaultCount > 1 {
				addErr(fmt.Sprintf("条件网关 %q 只能配置一条默认分支 (is_default: true)，当前有 %d 条", n.Key, defaultCount))
			}
		case NodeEnd:
			if len(outs) > 0 {
				addErr(fmt.Sprintf("结束节点 %q 不允许存在出边", n.Key))
			}
		default:
			if len(outs) > 1 {
				addErr(fmt.Sprintf("非网关节点 %q 最多允许 1 条出边（分支请使用 gateway 节点），当前有 %d 条", n.Key, len(outs)))
			}
		}
	}

	// Kahn's algorithm for cycle detection + topological order.
	queue := make([]string, 0, len(nodeByKey))
	for _, n := range g.Nodes {
		if _, ok := nodeByKey[n.Key]; ok && inDegree[n.Key] == 0 {
			queue = append(queue, n.Key)
		}
	}
	topo := make([]string, 0, len(nodeByKey))
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		topo = append(topo, cur)
		for _, e := range outgoing[cur] {
			inDegree[e.To]--
			if inDegree[e.To] == 0 {
				queue = append(queue, e.To)
			}
		}
	}
	if len(topo) < len(nodeByKey) {
		cyclic := make([]string, 0)
		for k, deg := range inDegree {
			if deg > 0 {
				cyclic = append(cyclic, k)
			}
		}
		sort.Strings(cyclic)
		addErr(fmt.Sprintf("流程图存在环路（DAG 校验失败），涉及节点: %s", strings.Join(cyclic, ", ")))
	} else {
		res.TopologicalOrder = topo
	}

	// BFS reachability from start node.
	if len(startKeys) == 1 {
		visited := map[string]bool{startKeys[0]: true}
		bfs := []string{startKeys[0]}
		for len(bfs) > 0 {
			cur := bfs[0]
			bfs = bfs[1:]
			for _, e := range outgoing[cur] {
				if !visited[e.To] {
					visited[e.To] = true
					bfs = append(bfs, e.To)
				}
			}
		}
		res.ReachableCount = len(visited)
		if len(visited) < len(nodeByKey) {
			unreachable := make([]string, 0)
			for k := range nodeByKey {
				if !visited[k] {
					unreachable = append(unreachable, k)
				}
			}
			sort.Strings(unreachable)
			addErr(fmt.Sprintf("存在从 start 节点不可达的孤立节点: %s", strings.Join(unreachable, ", ")))
		}
	}

	res.Valid = len(res.Errors) == 0
	return res
}

func isValidNodeType(t NodeType) bool {
	switch t {
	case NodeStart, NodeApproval, NodeGateway, NodeFreezeGate, NodeScriptTask, NodeServiceTask, NodeEnd:
		return true
	}
	return false
}

func validateNodeConfig(n Node, addErr func(string)) {
	switch n.Type {
	case NodeApproval:
		if n.Approval != nil && n.Approval.Mode != "" && n.Approval.Mode != "any" && n.Approval.Mode != "all" {
			addErr(fmt.Sprintf("审批节点 %q 的 mode 仅支持 any 或 all，当前为 %q", n.Key, n.Approval.Mode))
		}
	case NodeScriptTask:
		if n.ScriptTask == nil || (strings.TrimSpace(n.ScriptTask.ScriptCode) == "" && strings.TrimSpace(n.ScriptTask.InlineContent) == "") {
			addErr(fmt.Sprintf("脚本节点 %q 必须指定 script_code 或 inline_content", n.Key))
			return
		}
		if fp := n.ScriptTask.FailurePolicy; fp != "" && fp != FailurePolicyWaitRetry && fp != FailurePolicyContinue {
			addErr(fmt.Sprintf("脚本节点 %q 的 failure_policy %q 无效", n.Key, fp))
		}
	case NodeServiceTask:
		if n.ServiceTask == nil {
			addErr(fmt.Sprintf("服务动作节点 %q 缺少 service_task 配置", n.Key))
			return
		}
		switch n.ServiceTask.Action {
		case ActionIAMTempBinding, ActionHTTPWebhook, ActionNotify, ActionK8sChange, ActionAppRelease:
		default:
			addErr(fmt.Sprintf("服务动作节点 %q 的 action %q 不受支持", n.Key, n.ServiceTask.Action))
		}
		if fp := n.ServiceTask.FailurePolicy; fp != "" && fp != FailurePolicyWaitRetry && fp != FailurePolicyContinue {
			addErr(fmt.Sprintf("服务动作节点 %q 的 failure_policy %q 无效", n.Key, fp))
		}
	}
}

// FindNode returns the node with the given key from the graph.
func (g Graph) FindNode(key string) (Node, bool) {
	for _, n := range g.Nodes {
		if n.Key == key {
			return n, true
		}
	}
	return Node{}, false
}

// StartNode returns the start node of the graph.
func (g Graph) StartNode() (Node, bool) {
	for _, n := range g.Nodes {
		if n.Type == NodeStart {
			return n, true
		}
	}
	return Node{}, false
}

// OutgoingEdges returns all outgoing edges for a node key.
func (g Graph) OutgoingEdges(key string) []Edge {
	out := make([]Edge, 0, 2)
	for _, e := range g.Edges {
		if e.From == key {
			out = append(out, e)
		}
	}
	return out
}

// SelectGatewayEdge evaluates outgoing edges of an XOR gateway in priority order
// and falls back to the mandatory default edge if none match.
func SelectGatewayEdge(edges []Edge, vars map[string]any) (*Edge, error) {
	if len(edges) == 0 {
		return nil, errors.New("条件网关没有可路由的出边")
	}
	type indexedEdge struct {
		idx  int
		edge Edge
	}
	conds := make([]indexedEdge, 0, len(edges))
	var defaultEdge *Edge
	for i, e := range edges {
		if e.IsDefault {
			cp := e
			defaultEdge = &cp
		} else {
			conds = append(conds, indexedEdge{idx: i, edge: e})
		}
	}
	sort.SliceStable(conds, func(i, j int) bool {
		if conds[i].edge.Priority != conds[j].edge.Priority {
			return conds[i].edge.Priority < conds[j].edge.Priority
		}
		return conds[i].idx < conds[j].idx
	})
	for _, item := range conds {
		matched, err := EvaluateCondition(item.edge.Condition, vars)
		if err != nil {
			return nil, fmt.Errorf("网关条件 %q 求值失败: %w", item.edge.Condition, err)
		}
		if matched {
			cp := item.edge
			return &cp, nil
		}
	}
	if defaultEdge != nil {
		return defaultEdge, nil
	}
	return nil, errors.New("条件网关无匹配条件且缺少默认分支")
}

// --- Variable Lookup & Template Rendering ---

// LookupPath resolves dot-separated paths (e.g. "form.env", "steps.check.exit_code")
// inside a nested map/struct variable context without panicking.
func LookupPath(vars map[string]any, path string) (any, bool) {
	path = strings.TrimSpace(path)
	if path == "" || vars == nil {
		return nil, false
	}
	parts := strings.Split(path, ".")
	var cur any = vars
	for _, part := range parts {
		if part == "" {
			return nil, false
		}
		switch m := cur.(type) {
		case map[string]any:
			val, ok := m[part]
			if !ok {
				return nil, false
			}
			cur = val
		case map[string]string:
			val, ok := m[part]
			if !ok {
				return nil, false
			}
			cur = val
		default:
			return nil, false
		}
	}
	return cur, true
}

// RenderTemplate substitutes {{path.to.var}} placeholders with stringified values from vars.
func RenderTemplate(tpl string, vars map[string]any) string {
	if !strings.Contains(tpl, "{{") {
		return tpl
	}
	return templateVarRe.ReplaceAllStringFunc(tpl, func(match string) string {
		sub := templateVarRe.FindStringSubmatch(match)
		if len(sub) < 2 {
			return ""
		}
		val, ok := LookupPath(vars, sub[1])
		if !ok || val == nil {
			return ""
		}
		return formatValue(val)
	})
}

// RenderValue recursively renders template strings inside maps, slices, or scalars.
// When a string is solely a single "{{path}}" expression, it returns the raw typed value if found.
func RenderValue(v any, vars map[string]any) any {
	switch val := v.(type) {
	case string:
		trimmed := strings.TrimSpace(val)
		if matches := templateVarRe.FindStringSubmatchIndex(trimmed); len(matches) == 4 && matches[0] == 0 && matches[1] == len(trimmed) {
			path := trimmed[matches[2]:matches[3]]
			if resolved, ok := LookupPath(vars, path); ok {
				return resolved
			}
			return ""
		}
		return RenderTemplate(val, vars)
	case map[string]any:
		out := make(map[string]any, len(val))
		for k, item := range val {
			out[k] = RenderValue(item, vars)
		}
		return out
	case []any:
		out := make([]any, len(val))
		for i, item := range val {
			out[i] = RenderValue(item, vars)
		}
		return out
	default:
		return v
	}
}

// RenderParams renders all values in a parameter map against workflow variables.
func RenderParams(params map[string]any, vars map[string]any) map[string]any {
	out := make(map[string]any, len(params))
	for k, v := range params {
		out[k] = RenderValue(v, vars)
	}
	return out
}

// RenderStringMap renders all string values in a map against workflow variables.
func RenderStringMap(params map[string]string, vars map[string]any) map[string]string {
	out := make(map[string]string, len(params))
	for k, v := range params {
		out[k] = RenderTemplate(v, vars)
	}
	return out
}

func formatValue(v any) string {
	switch val := v.(type) {
	case string:
		return val
	case bool:
		return strconv.FormatBool(val)
	case int:
		return strconv.Itoa(val)
	case int64:
		return strconv.FormatInt(val, 10)
	case int32:
		return strconv.FormatInt(int64(val), 10)
	case float64:
		if math.Trunc(val) == val {
			return strconv.FormatInt(int64(val), 10)
		}
		return strconv.FormatFloat(val, 'f', -1, 64)
	case json.Number:
		return val.String()
	default:
		raw, err := json.Marshal(val)
		if err != nil {
			return fmt.Sprint(val)
		}
		return string(raw)
	}
}

// --- Dynamic Form Validation ---

// ValidateForm validates input form values against schema, applies defaults, coerces basic types,
// and returns the normalized form map plus keys of any secret fields for log redaction.
func ValidateForm(schema []FormField, input map[string]any) (map[string]any, []string, error) {
	normalized := make(map[string]any, len(input)+len(schema))
	for k, v := range input {
		normalized[k] = v
	}
	secretKeys := make([]string, 0)
	for _, field := range schema {
		if field.Key == "" {
			continue
		}
		if field.Secret || field.Type == "secret" {
			secretKeys = append(secretKeys, field.Key)
		}
		val, exists := normalized[field.Key]
		if (!exists || isEmptyValue(val)) && field.Default != nil {
			val = field.Default
			normalized[field.Key] = val
			exists = true
		}
		if field.Required && (!exists || isEmptyValue(val)) {
			label := field.Label
			if label == "" {
				label = field.Key
			}
			return nil, nil, fmt.Errorf("表单必填字段 %q (%s) 不能为空", label, field.Key)
		}
		if !exists || val == nil {
			continue
		}
		switch field.Type {
		case "number":
			num, ok := toFloat64(val)
			if !ok {
				if s, isStr := val.(string); isStr {
					parsed, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
					if err != nil {
						return nil, nil, fmt.Errorf("字段 %q 必须为数字", field.Key)
					}
					num = parsed
				} else {
					return nil, nil, fmt.Errorf("字段 %q 必须为数字", field.Key)
				}
			}
			normalized[field.Key] = num
		case "boolean":
			switch b := val.(type) {
			case bool:
				normalized[field.Key] = b
			case string:
				parsed, err := strconv.ParseBool(strings.TrimSpace(b))
				if err != nil {
					return nil, nil, fmt.Errorf("字段 %q 必须为布尔值", field.Key)
				}
				normalized[field.Key] = parsed
			default:
				return nil, nil, fmt.Errorf("字段 %q 必须为布尔值", field.Key)
			}
		case "select":
			if len(field.Options) > 0 {
				strVal := formatValue(val)
				if !slices.Contains(field.Options, strVal) {
					return nil, nil, fmt.Errorf("字段 %q 的值 %q 不在允许选项 %v 中", field.Key, strVal, field.Options)
				}
			}
		}
	}
	return normalized, secretKeys, nil
}

func isEmptyValue(v any) bool {
	if v == nil {
		return true
	}
	if s, ok := v.(string); ok {
		return strings.TrimSpace(s) == ""
	}
	return false
}

// --- Safe Expression Parser & Evaluator (No eval / No shell) ---

type tokenKind int

const (
	tokEOF tokenKind = iota
	tokIdent
	tokString
	tokNumber
	tokBool
	tokNull
	tokLParen
	tokRParen
	tokLBracket
	tokRBracket
	tokComma
	tokAnd
	tokOr
	tokNot
	tokEq
	tokNeq
	tokGt
	tokGte
	tokLt
	tokLte
	tokIn
	tokContains
)

type token struct {
	kind tokenKind
	raw  string
	num  float64
	b    bool
}

func tokenize(src string) ([]token, error) {
	if len(src) > maxExprLength {
		return nil, fmt.Errorf("条件表达式长度超过上限 %d", maxExprLength)
	}
	var tokens []token
	i := 0
	n := len(src)
	for i < n {
		ch := src[i]
		if unicode.IsSpace(rune(ch)) {
			i++
			continue
		}
		switch ch {
		case '(':
			tokens = append(tokens, token{kind: tokLParen, raw: "("})
			i++
		case ')':
			tokens = append(tokens, token{kind: tokRParen, raw: ")"})
			i++
		case '[':
			tokens = append(tokens, token{kind: tokLBracket, raw: "["})
			i++
		case ']':
			tokens = append(tokens, token{kind: tokRBracket, raw: "]"})
			i++
		case ',':
			tokens = append(tokens, token{kind: tokComma, raw: ","})
			i++
		case '&':
			if i+1 < n && src[i+1] == '&' {
				tokens = append(tokens, token{kind: tokAnd, raw: "&&"})
				i += 2
			} else {
				return nil, fmt.Errorf("非法字符 '&' (位置 %d)，逻辑与请使用 '&&'", i)
			}
		case '|':
			if i+1 < n && src[i+1] == '|' {
				tokens = append(tokens, token{kind: tokOr, raw: "||"})
				i += 2
			} else {
				return nil, fmt.Errorf("非法字符 '|' (位置 %d)，逻辑或请使用 '||'", i)
			}
		case '=':
			if i+1 < n && src[i+1] == '=' {
				tokens = append(tokens, token{kind: tokEq, raw: "=="})
				i += 2
			} else {
				return nil, fmt.Errorf("非法运算符 '=' (位置 %d)，相等判断请使用 '=='", i)
			}
		case '!':
			if i+1 < n && src[i+1] == '=' {
				tokens = append(tokens, token{kind: tokNeq, raw: "!="})
				i += 2
			} else {
				tokens = append(tokens, token{kind: tokNot, raw: "!"})
				i++
			}
		case '>':
			if i+1 < n && src[i+1] == '=' {
				tokens = append(tokens, token{kind: tokGte, raw: ">="})
				i += 2
			} else {
				tokens = append(tokens, token{kind: tokGt, raw: ">"})
				i++
			}
		case '<':
			if i+1 < n && src[i+1] == '=' {
				tokens = append(tokens, token{kind: tokLte, raw: "<="})
				i += 2
			} else {
				tokens = append(tokens, token{kind: tokLt, raw: "<"})
				i++
			}
		case '\'', '"':
			quote := ch
			i++
			var sb strings.Builder
			closed := false
			for i < n {
				c := src[i]
				if c == '\\' && i+1 < n {
					next := src[i+1]
					switch next {
					case 'n':
						sb.WriteByte('\n')
					case 't':
						sb.WriteByte('\t')
					case 'r':
						sb.WriteByte('\r')
					case '\\', '\'', '"':
						sb.WriteByte(next)
					default:
						sb.WriteByte(next)
					}
					i += 2
					continue
				}
				if c == quote {
					closed = true
					i++
					break
				}
				sb.WriteByte(c)
				i++
			}
			if !closed {
				return nil, errors.New("字符串字面量未闭合")
			}
			tokens = append(tokens, token{kind: tokString, raw: sb.String()})
		default:
			if (ch >= '0' && ch <= '9') || (ch == '-' && i+1 < n && src[i+1] >= '0' && src[i+1] <= '9') {
				start := i
				if ch == '-' {
					i++
				}
				hasDot := false
				for i < n {
					c := src[i]
					if c >= '0' && c <= '9' {
						i++
					} else if c == '.' && !hasDot {
						hasDot = true
						i++
					} else {
						break
					}
				}
				rawNum := src[start:i]
				parsed, err := strconv.ParseFloat(rawNum, 64)
				if err != nil {
					return nil, fmt.Errorf("无效数字 %q: %w", rawNum, err)
				}
				tokens = append(tokens, token{kind: tokNumber, raw: rawNum, num: parsed})
				continue
			}
			if isIdentStart(ch) {
				start := i
				for i < n && isIdentPart(src[i]) {
					i++
				}
				word := src[start:i]
				switch word {
				case "true":
					tokens = append(tokens, token{kind: tokBool, raw: word, b: true})
				case "false":
					tokens = append(tokens, token{kind: tokBool, raw: word, b: false})
				case "null", "nil":
					tokens = append(tokens, token{kind: tokNull, raw: word})
				case "in":
					tokens = append(tokens, token{kind: tokIn, raw: word})
				case "contains":
					tokens = append(tokens, token{kind: tokContains, raw: word})
				default:
					tokens = append(tokens, token{kind: tokIdent, raw: word})
				}
				continue
			}
			return nil, fmt.Errorf("无法识别的字符 %q (位置 %d)", ch, i)
		}
	}
	tokens = append(tokens, token{kind: tokEOF})
	return tokens, nil
}

func isIdentStart(ch byte) bool {
	return (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || ch == '_'
}

func isIdentPart(ch byte) bool {
	return isIdentStart(ch) || (ch >= '0' && ch <= '9') || ch == '.' || ch == '-'
}

type exprNode interface {
	eval(vars map[string]any) (any, error)
}

type literalExpr struct {
	val any
}

func (l literalExpr) eval(_ map[string]any) (any, error) { return l.val, nil }

type listExpr struct {
	items []exprNode
}

func (l listExpr) eval(vars map[string]any) (any, error) {
	out := make([]any, len(l.items))
	for i, it := range l.items {
		v, err := it.eval(vars)
		if err != nil {
			return nil, err
		}
		out[i] = v
	}
	return out, nil
}

type identExpr struct {
	path string
}

func (id identExpr) eval(vars map[string]any) (any, error) {
	val, ok := LookupPath(vars, id.path)
	if !ok {
		return nil, nil
	}
	return val, nil
}

type notExpr struct {
	inner exprNode
}

func (n notExpr) eval(vars map[string]any) (any, error) {
	v, err := n.inner.eval(vars)
	if err != nil {
		return nil, err
	}
	return !isTruthy(v), nil
}

type binaryExpr struct {
	op          tokenKind
	left, right exprNode
}

func (b binaryExpr) eval(vars map[string]any) (any, error) {
	switch b.op {
	case tokAnd:
		lv, err := b.left.eval(vars)
		if err != nil {
			return nil, err
		}
		if !isTruthy(lv) {
			return false, nil
		}
		rv, err := b.right.eval(vars)
		if err != nil {
			return nil, err
		}
		return isTruthy(rv), nil
	case tokOr:
		lv, err := b.left.eval(vars)
		if err != nil {
			return nil, err
		}
		if isTruthy(lv) {
			return true, nil
		}
		rv, err := b.right.eval(vars)
		if err != nil {
			return nil, err
		}
		return isTruthy(rv), nil
	}
	lv, err := b.left.eval(vars)
	if err != nil {
		return nil, err
	}
	rv, err := b.right.eval(vars)
	if err != nil {
		return nil, err
	}
	switch b.op {
	case tokEq:
		return valuesEqual(lv, rv), nil
	case tokNeq:
		return !valuesEqual(lv, rv), nil
	case tokGt, tokGte, tokLt, tokLte:
		cmp, ok := compareOrdered(lv, rv)
		if !ok {
			return false, nil
		}
		switch b.op {
		case tokGt:
			return cmp > 0, nil
		case tokGte:
			return cmp >= 0, nil
		case tokLt:
			return cmp < 0, nil
		case tokLte:
			return cmp <= 0, nil
		}
	case tokIn:
		return valueIn(lv, rv), nil
	case tokContains:
		return valueContains(lv, rv), nil
	}
	return false, fmt.Errorf("不支持的运算符")
}

type exprParser struct {
	tokens []token
	pos    int
	depth  int
}

func (p *exprParser) peek() token {
	if p.pos >= len(p.tokens) {
		return token{kind: tokEOF}
	}
	return p.tokens[p.pos]
}

func (p *exprParser) next() token {
	t := p.peek()
	if p.pos < len(p.tokens) {
		p.pos++
	}
	return t
}

func (p *exprParser) parseOr() (exprNode, error) {
	left, err := p.parseAnd()
	if err != nil {
		return nil, err
	}
	for p.peek().kind == tokOr {
		p.next()
		right, err := p.parseAnd()
		if err != nil {
			return nil, err
		}
		left = binaryExpr{op: tokOr, left: left, right: right}
	}
	return left, nil
}

func (p *exprParser) parseAnd() (exprNode, error) {
	left, err := p.parseNot()
	if err != nil {
		return nil, err
	}
	for p.peek().kind == tokAnd {
		p.next()
		right, err := p.parseNot()
		if err != nil {
			return nil, err
		}
		left = binaryExpr{op: tokAnd, left: left, right: right}
	}
	return left, nil
}

func (p *exprParser) parseNot() (exprNode, error) {
	if p.peek().kind == tokNot {
		p.next()
		p.depth++
		if p.depth > maxExprDepth {
			return nil, errors.New("条件表达式嵌套层级过深")
		}
		inner, err := p.parseNot()
		p.depth--
		if err != nil {
			return nil, err
		}
		return notExpr{inner: inner}, nil
	}
	return p.parseComparison()
}

func (p *exprParser) parseComparison() (exprNode, error) {
	left, err := p.parsePrimary()
	if err != nil {
		return nil, err
	}
	switch p.peek().kind {
	case tokEq, tokNeq, tokGt, tokGte, tokLt, tokLte, tokIn, tokContains:
		op := p.next().kind
		right, err := p.parsePrimary()
		if err != nil {
			return nil, err
		}
		return binaryExpr{op: op, left: left, right: right}, nil
	}
	return left, nil
}

func (p *exprParser) parsePrimary() (exprNode, error) {
	tok := p.peek()
	switch tok.kind {
	case tokLParen:
		p.next()
		p.depth++
		if p.depth > maxExprDepth {
			return nil, errors.New("条件表达式括号嵌套过深")
		}
		node, err := p.parseOr()
		p.depth--
		if err != nil {
			return nil, err
		}
		if p.peek().kind != tokRParen {
			return nil, errors.New("条件表达式缺少右括号 ')'")
		}
		p.next()
		return node, nil
	case tokLBracket:
		p.next()
		items := make([]exprNode, 0)
		if p.peek().kind != tokRBracket {
			for {
				item, err := p.parsePrimary()
				if err != nil {
					return nil, err
				}
				items = append(items, item)
				if p.peek().kind == tokComma {
					p.next()
					continue
				}
				break
			}
		}
		if p.peek().kind != tokRBracket {
			return nil, errors.New("数组字面量缺少右括号 ']'")
		}
		p.next()
		return listExpr{items: items}, nil
	case tokString:
		p.next()
		return literalExpr{val: tok.raw}, nil
	case tokNumber:
		p.next()
		return literalExpr{val: tok.num}, nil
	case tokBool:
		p.next()
		return literalExpr{val: tok.b}, nil
	case tokNull:
		p.next()
		return literalExpr{val: nil}, nil
	case tokIdent:
		p.next()
		return identExpr{path: tok.raw}, nil
	default:
		return nil, fmt.Errorf("意外的语法符号 %q", tok.raw)
	}
}

func parseExpression(expr string) (exprNode, error) {
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return nil, errors.New("条件表达式不能为空")
	}
	tokens, err := tokenize(expr)
	if err != nil {
		return nil, err
	}
	parser := &exprParser{tokens: tokens}
	root, err := parser.parseOr()
	if err != nil {
		return nil, err
	}
	if parser.peek().kind != tokEOF {
		return nil, fmt.Errorf("条件表达式末尾存在多余内容 %q", parser.peek().raw)
	}
	return root, nil
}

// ParseCondition validates condition syntax without evaluating it.
func ParseCondition(expr string) error {
	_, err := parseExpression(expr)
	return err
}

// EvaluateCondition safely parses and evaluates a boolean condition against workflow variables.
func EvaluateCondition(expr string, vars map[string]any) (bool, error) {
	root, err := parseExpression(expr)
	if err != nil {
		return false, err
	}
	val, err := root.eval(vars)
	if err != nil {
		return false, err
	}
	return isTruthy(val), nil
}

func isTruthy(v any) bool {
	if v == nil {
		return false
	}
	switch x := v.(type) {
	case bool:
		return x
	case string:
		return x != ""
	case float64:
		return x != 0
	case int:
		return x != 0
	case int64:
		return x != 0
	case []any:
		return len(x) > 0
	case []string:
		return len(x) > 0
	case map[string]any:
		return len(x) > 0
	default:
		return true
	}
}

func toFloat64(v any) (float64, bool) {
	switch x := v.(type) {
	case int:
		return float64(x), true
	case int32:
		return float64(x), true
	case int64:
		return float64(x), true
	case uint:
		return float64(x), true
	case uint64:
		return float64(x), true
	case float32:
		return float64(x), true
	case float64:
		return x, true
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	default:
		return 0, false
	}
}

func valuesEqual(a, b any) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	if fa, ok := toFloat64(a); ok {
		if fb, ok2 := toFloat64(b); ok2 {
			return fa == fb
		}
	}
	if ba, ok := a.(bool); ok {
		if bb, ok2 := b.(bool); ok2 {
			return ba == bb
		}
	}
	if sa, ok := a.(string); ok {
		if sb, ok2 := b.(string); ok2 {
			return sa == sb
		}
	}
	return formatValue(a) == formatValue(b)
}

func compareOrdered(a, b any) (int, bool) {
	if a == nil || b == nil {
		return 0, false
	}
	if fa, ok := toFloat64(a); ok {
		if fb, ok2 := toFloat64(b); ok2 {
			switch {
			case fa < fb:
				return -1, true
			case fa > fb:
				return 1, true
			default:
				return 0, true
			}
		}
	}
	sa, ok1 := a.(string)
	sb, ok2 := b.(string)
	if ok1 && ok2 {
		return strings.Compare(sa, sb), true
	}
	return 0, false
}

func valueIn(item, container any) bool {
	if container == nil {
		return false
	}
	switch list := container.(type) {
	case []any:
		for _, elem := range list {
			if valuesEqual(item, elem) {
				return true
			}
		}
	case []string:
		for _, elem := range list {
			if valuesEqual(item, elem) {
				return true
			}
		}
	case string:
		if itemStr, ok := item.(string); ok {
			return strings.Contains(list, itemStr)
		}
	}
	return false
}

func valueContains(container, item any) bool {
	if container == nil {
		return false
	}
	switch c := container.(type) {
	case string:
		return strings.Contains(c, formatValue(item))
	case []any:
		for _, elem := range c {
			if valuesEqual(elem, item) {
				return true
			}
		}
	case []string:
		for _, elem := range c {
			if valuesEqual(elem, item) {
				return true
			}
		}
	}
	return false
}
