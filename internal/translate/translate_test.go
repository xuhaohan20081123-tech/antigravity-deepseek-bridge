package translate

import (
	"encoding/json"
	"strings"
	"testing"
)

// Antigravity sends tool results under role "model" instead of "user".
// Getting this wrong silently turns every tool result into an empty assistant
// message and the agent loop dies, so it is the single most important test here.
func TestBuildRequestToolResultUnderModelRole(t *testing.T) {
	req := Request{
		Contents: []Content{
			{Role: "user", Parts: []Part{{Text: "list files"}}},
			{Role: "model", Parts: []Part{{FunctionCall: &FunctionCall{Name: "run_command", Args: json.RawMessage(`{"CommandLine":"ls"}`)}}}},
			{Role: "model", Parts: []Part{{FunctionResp: &FunctionResp{Name: "run_command", Response: json.RawMessage(`{"output":"a.txt"}`)}}}},
		},
	}

	out, err := BuildRequest(req, "upstream-model", true, 1024)
	if err != nil {
		t.Fatalf("BuildRequest: %v", err)
	}
	var body struct {
		Model    string          `json:"model"`
		Messages []OpenAIMessage `json:"messages"`
		Stream   bool            `json:"stream"`
	}
	if err := json.Unmarshal(out, &body); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	if body.Model != "upstream-model" || !body.Stream {
		t.Fatalf("unexpected body header: %+v", body)
	}

	var assistantIdx, toolIdx = -1, -1
	for i, m := range body.Messages {
		switch m.Role {
		case "assistant":
			if len(m.ToolCalls) > 0 {
				assistantIdx = i
			}
		case "tool":
			toolIdx = i
		}
	}
	if assistantIdx < 0 {
		t.Fatal("no assistant message carrying tool_calls")
	}
	if toolIdx < 0 {
		t.Fatalf("tool result was not mapped to a role=tool message: %+v", body.Messages)
	}
	if body.Messages[toolIdx].ToolCallID != body.Messages[assistantIdx].ToolCalls[0].ID {
		t.Fatalf("tool_call_id %q does not match emitted id %q",
			body.Messages[toolIdx].ToolCallID, body.Messages[assistantIdx].ToolCalls[0].ID)
	}
}

func TestBuildRequestPreservesReasoningAcrossToolCalls(t *testing.T) {
	const reasoning = "I need the file contents before answering.\nThe next call must read a.txt."
	signature := EncodeReasoningSignature(reasoning)

	req := Request{
		Contents: []Content{
			{Role: "user", Parts: []Part{{Text: "read a.txt"}}},
			{Role: "model", Parts: []Part{{
				FunctionCall:     &FunctionCall{Name: "read_file", Args: json.RawMessage(`{"path":"a.txt"}`)},
				ThoughtSignature: signature,
			}}},
			{Role: "model", Parts: []Part{{
				FunctionResp: &FunctionResp{Name: "read_file", Response: json.RawMessage(`{"content":"hello"}`)},
			}}},
		},
		Tools: []Tool{{FunctionDeclarations: []FunctionDecl{{
			Name:       "read_file",
			Parameters: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}}}`),
		}}}},
	}

	out, err := BuildRequest(req, "deepseek-flash", true, 1024)
	if err != nil {
		t.Fatalf("BuildRequest: %v", err)
	}
	var body struct {
		Messages []OpenAIMessage `json:"messages"`
	}
	if err := json.Unmarshal(out, &body); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	var assistantIdx, toolIdx = -1, -1
	for i, m := range body.Messages {
		if m.Role == "assistant" && len(m.ToolCalls) > 0 {
			assistantIdx = i
		}
		if m.Role == "tool" {
			toolIdx = i
		}
	}
	if assistantIdx < 0 || toolIdx < 0 {
		t.Fatalf("assistant/tool messages missing: %+v", body.Messages)
	}
	if got := body.Messages[assistantIdx].ReasoningContent; got == nil || *got != reasoning {
		t.Fatalf("reasoning_content = %v, want %q", got, reasoning)
	}
	if body.Messages[toolIdx].ToolCallID != body.Messages[assistantIdx].ToolCalls[0].ID {
		t.Fatalf("tool_call_id mismatch: %+v", body.Messages)
	}
}

func TestBuildRequestPreservesReasoningWithoutToolCall(t *testing.T) {
	const reasoning = "This is the exact DeepSeek reasoning from a prior answer."
	signature := EncodeReasoningSignature(reasoning)

	req := Request{
		Contents: []Content{
			{Role: "user", Parts: []Part{{Text: "first question"}}},
			{Role: "model", Parts: []Part{
				{Text: "different display-only thought", Thought: true},
				{Text: "first answer", ThoughtSignature: signature},
			}},
			{Role: "user", Parts: []Part{{Text: "now use a tool"}}},
		},
		Tools: []Tool{{FunctionDeclarations: []FunctionDecl{{Name: "probe"}}}},
	}

	out, err := BuildRequest(req, "deepseek-flash", true, 1024)
	if err != nil {
		t.Fatalf("BuildRequest: %v", err)
	}
	var body struct {
		Messages []OpenAIMessage `json:"messages"`
	}
	if err := json.Unmarshal(out, &body); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	var assistant *OpenAIMessage
	for i := range body.Messages {
		if body.Messages[i].Role == "assistant" {
			assistant = &body.Messages[i]
			break
		}
	}
	if assistant == nil {
		t.Fatalf("assistant message missing: %+v", body.Messages)
	}
	if assistant.ReasoningContent == nil || *assistant.ReasoningContent != reasoning {
		t.Fatalf("reasoning_content = %v, want exact signature payload %q",
			assistant.ReasoningContent, reasoning)
	}
}

func TestBuildRequestFallsBackToVisibleThoughtText(t *testing.T) {
	const reasoning = "fallback reasoning without a signature"
	req := Request{
		Contents: []Content{
			{Role: "user", Parts: []Part{{Text: "first"}}},
			{Role: "model", Parts: []Part{{Text: reasoning, Thought: true}, {Text: "answer"}}},
			{Role: "user", Parts: []Part{{Text: "second"}}},
		},
		Tools: []Tool{{FunctionDeclarations: []FunctionDecl{{Name: "probe"}}}},
	}

	out, err := BuildRequest(req, "deepseek-flash", false, 1024)
	if err != nil {
		t.Fatalf("BuildRequest: %v", err)
	}
	var body struct {
		Messages []OpenAIMessage `json:"messages"`
	}
	if err := json.Unmarshal(out, &body); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	for _, m := range body.Messages {
		if m.Role == "assistant" {
			if m.ReasoningContent == nil || *m.ReasoningContent != reasoning {
				t.Fatalf("reasoning_content = %v, want %q", m.ReasoningContent, reasoning)
			}
			return
		}
	}
	t.Fatalf("assistant message missing: %+v", body.Messages)
}

func TestBuildRequestKeepsEmptyReasoningForToolEnabledRequest(t *testing.T) {
	req := Request{
		Contents: []Content{
			{Role: "user", Parts: []Part{{Text: "call a tool"}}},
			{Role: "model", Parts: []Part{{
				FunctionCall:     &FunctionCall{Name: "probe", Args: json.RawMessage(`{}`)},
				ThoughtSignature: dummySig,
			}}},
			{Role: "model", Parts: []Part{{
				FunctionResp: &FunctionResp{Name: "probe", Response: json.RawMessage(`{"ok":true}`)},
			}}},
		},
		Tools: []Tool{{FunctionDeclarations: []FunctionDecl{{Name: "probe"}}}},
	}

	out, err := BuildRequest(req, "deepseek-flash", true, 1024)
	if err != nil {
		t.Fatalf("BuildRequest: %v", err)
	}
	var body struct {
		Messages []map[string]json.RawMessage `json:"messages"`
	}
	if err := json.Unmarshal(out, &body); err != nil {
		t.Fatalf("unmarshal raw messages: %v", err)
	}
	for _, m := range body.Messages {
		var role string
		if err := json.Unmarshal(m["role"], &role); err != nil {
			t.Fatalf("decode role: %v", err)
		}
		if role != "assistant" {
			continue
		}
		raw, ok := m["reasoning_content"]
		if !ok {
			t.Fatal("tool-enabled assistant turn omitted reasoning_content")
		}
		var reasoning string
		if err := json.Unmarshal(raw, &reasoning); err != nil {
			t.Fatalf("decode reasoning_content: %v", err)
		}
		if reasoning != "" {
			t.Fatalf("reasoning_content = %q, want empty string", reasoning)
		}
		return
	}
	t.Fatal("assistant message missing")
}

func TestBuildRequestOmitsDeepSeekReasoningForOtherProviders(t *testing.T) {
	req := Request{
		Contents: []Content{
			{Role: "user", Parts: []Part{{Text: "first"}}},
			{Role: "model", Parts: []Part{{Text: "answer", ThoughtSignature: EncodeReasoningSignature("reasoning")}}},
		},
		Tools: []Tool{{FunctionDeclarations: []FunctionDecl{{Name: "probe"}}}},
	}

	out, err := BuildRequest(req, "gpt-4.1", true, 1024)
	if err != nil {
		t.Fatalf("BuildRequest: %v", err)
	}
	var body struct {
		Messages []map[string]json.RawMessage `json:"messages"`
	}
	if err := json.Unmarshal(out, &body); err != nil {
		t.Fatalf("unmarshal raw messages: %v", err)
	}
	for _, m := range body.Messages {
		var role string
		if err := json.Unmarshal(m["role"], &role); err != nil {
			t.Fatalf("decode role: %v", err)
		}
		if role == "assistant" {
			if _, ok := m["reasoning_content"]; ok {
				t.Fatal("non-DeepSeek provider received reasoning_content")
			}
			return
		}
	}
	t.Fatal("assistant message missing")
}

func TestBuildRequestMapsToolsAndClampsTokens(t *testing.T) {
	req := Request{
		Contents: []Content{{Role: "user", Parts: []Part{{Text: "hi"}}}},
		Tools: []Tool{{FunctionDeclarations: []FunctionDecl{{
			Name:                 "write_file",
			Description:          "Write a file",
			ParametersJSONSchema: json.RawMessage(`{"type":"object","properties":{"Path":{"type":"string"}},"required":["Path"]}`),
		}}}},
		GenerationConfig: &GenerationConfig{MaxOutputTokens: 65535},
	}

	out, _ := BuildRequest(req, "m", false, 32000)
	var body struct {
		MaxTokens int       `json:"max_tokens"`
		Tools     []OAITool `json:"tools"`
	}
	if err := json.Unmarshal(out, &body); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if body.MaxTokens != 32000 {
		t.Fatalf("max_tokens = %d, want 32000", body.MaxTokens)
	}
	if len(body.Tools) != 1 || body.Tools[0].Function.Name != "write_file" {
		t.Fatalf("tool declaration lost: %+v", body.Tools)
	}
	if !strings.Contains(string(body.Tools[0].Function.Parameters), `"Path"`) {
		t.Fatalf("parametersJsonSchema was not forwarded: %s", body.Tools[0].Function.Parameters)
	}
}

func TestBuildRequestNormalizesUppercaseSchemaTypes(t *testing.T) {
	req := Request{
		Contents: []Content{{Role: "user", Parts: []Part{{Text: "read"}}}},
		Tools: []Tool{{
			FunctionDeclarations: []FunctionDecl{{
				Name: "read_file",
				ParametersJSONSchema: json.RawMessage(`{
					"type":"OBJECT",
					"properties":{
						"AudioOptions":{
							"type":"OBJECT",
							"properties":{
								"EndTime":{"type":"INTEGER"},
								"Tags":{"type":"ARRAY","items":{"type":"STRING"},"maxItems":"12","minItems":"1"}
							}
						}
					},
					"required":["AudioOptions"]
				}`),
			}},
		}},
	}

	out, err := BuildRequest(req, "deepseek-v4-pro", false, 1024)
	if err != nil {
		t.Fatalf("BuildRequest: %v", err)
	}
	var body struct {
		Tools []struct {
			Function struct {
				Parameters map[string]any `json:"parameters"`
			} `json:"function"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(out, &body); err != nil {
		t.Fatalf("decode output: %v", err)
	}
	schema := body.Tools[0].Function.Parameters
	if schema["type"] != "object" {
		t.Fatalf("top-level type = %v", schema["type"])
	}
	audio := schema["properties"].(map[string]any)["AudioOptions"].(map[string]any)
	props := audio["properties"].(map[string]any)
	if props["EndTime"].(map[string]any)["type"] != "integer" {
		t.Fatalf("EndTime type = %v", props["EndTime"])
	}
	tags := props["Tags"].(map[string]any)
	if tags["type"] != "array" || tags["items"].(map[string]any)["type"] != "string" {
		t.Fatalf("Tags schema = %v", tags)
	}
	if tags["maxItems"] != float64(12) || tags["minItems"] != float64(1) {
		t.Fatalf("Tags constraints = %v", tags)
	}
}

func TestDecodeNonStream(t *testing.T) {
	src := `{"choices":[{"message":{"role":"assistant","content":"done","reasoning_content":"thinking",
	         "tool_calls":[{"id":"c1","type":"function","function":{"name":"read_file","arguments":"{\"Path\":\"a.txt\"}"}}]},
	         "finish_reason":"tool_calls"}],
	         "usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15}}`

	gr, err := DecodeNonStream(strings.NewReader(src), "gemini-3-pro-preview", false)
	if err != nil {
		t.Fatalf("DecodeNonStream: %v", err)
	}
	if gr.ModelVersion != "gemini-3-pro-preview" {
		t.Fatalf("modelVersion = %q", gr.ModelVersion)
	}
	c := gr.Candidates[0]
	if c.FinishReason != "STOP" {
		t.Fatalf("finishReason = %q, want STOP", c.FinishReason)
	}
	if len(c.Content.Parts) != 3 {
		t.Fatalf("want thought+text+functionCall, got %+v", c.Content.Parts)
	}
	if !c.Content.Parts[0].Thought {
		t.Fatal("reasoning_content should surface as a thought part")
	}
	if c.Content.Parts[2].FunctionCall == nil || c.Content.Parts[2].FunctionCall.Name != "read_file" {
		t.Fatalf("functionCall missing: %+v", c.Content.Parts[2])
	}
	if c.Content.Parts[2].ThoughtSignature == "" {
		t.Fatal("functionCall parts need a thoughtSignature")
	}
	if reasoning, ok := DecodeReasoningSignature(c.Content.Parts[2].ThoughtSignature); !ok || reasoning != "thinking" {
		t.Fatalf("decoded signature = %q, %v", reasoning, ok)
	}
	if gr.UsageMetadata == nil || gr.UsageMetadata.TotalTokenCount != 15 {
		t.Fatalf("usage lost: %+v", gr.UsageMetadata)
	}
}

func TestDecodeNonStreamDropThoughtsKeepsReasoningSignature(t *testing.T) {
	src := `{"choices":[{"message":{"role":"assistant","content":"done","reasoning_content":"private chain"},
	         "finish_reason":"stop"}]}`

	gr, err := DecodeNonStream(strings.NewReader(src), "deepseek-flash", true)
	if err != nil {
		t.Fatalf("DecodeNonStream: %v", err)
	}
	parts := gr.Candidates[0].Content.Parts
	if len(parts) != 1 || parts[0].Thought || parts[0].Text != "done" {
		t.Fatalf("dropThoughts did not leave only visible text: %+v", parts)
	}
	if reasoning, ok := DecodeReasoningSignature(parts[0].ThoughtSignature); !ok || reasoning != "private chain" {
		t.Fatalf("signature lost reasoning: %q, %v", reasoning, ok)
	}
}

func TestPumpStreamAccumulatesToolCalls(t *testing.T) {
	src := strings.Join([]string{
		`data: {"choices":[{"delta":{"reasoning_content":"Need to inspect "}}]}`,
		`data: {"choices":[{"delta":{"reasoning_content":"the directory."}}]}`,
		`data: {"choices":[{"delta":{"content":"Let me check. "}}]}`,
		`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c1","function":{"name":"run_command","arguments":"{\"Comm"}}]}}]}`,
		`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"andLine\":\"ls\"}"}}]}}]}`,
		`data: {"choices":[{"delta":{},"finish_reason":"tool_calls"}]}`,
		`data: [DONE]`,
	}, "\n")

	acc := NewAccum()
	var emitted strings.Builder
	emit := func(parts []Part, finish string, usage *Usage) {
		for _, p := range parts {
			emitted.WriteString(p.Text)
		}
	}
	if err := PumpStream(strings.NewReader(src), acc, emit); err != nil {
		t.Fatalf("PumpStream: %v", err)
	}
	if acc.Text.String() != "Let me check. " {
		t.Fatalf("text = %q", acc.Text.String())
	}
	parts := acc.ToolParts()
	if len(parts) != 1 || parts[0].FunctionCall == nil {
		t.Fatalf("tool parts = %+v", parts)
	}
	if got := string(parts[0].FunctionCall.Args); got != `{"CommandLine":"ls"}` {
		t.Fatalf("reassembled args = %s", got)
	}
	if reasoning, ok := DecodeReasoningSignature(parts[0].ThoughtSignature); !ok || reasoning != "Need to inspect the directory." {
		t.Fatalf("stream signature = %q, %v", reasoning, ok)
	}
	if acc.Finish != "tool_calls" {
		t.Fatalf("finish = %q", acc.Finish)
	}
}

func TestPumpStreamFinalPartsKeepReasoningWhenThoughtsAreHidden(t *testing.T) {
	src := strings.Join([]string{
		`data: {"choices":[{"delta":{"reasoning_content":"hidden "}}]}`,
		`data: {"choices":[{"delta":{"reasoning_content":"reasoning"}}]}`,
		`data: {"choices":[{"delta":{"content":"answer"}}]}`,
		`data: {"choices":[{"delta":{},"finish_reason":"stop"}]}`,
		`data: [DONE]`,
	}, "\n")

	acc := NewAccum()
	acc.DropThoughts = true
	var sawThought bool
	emit := func(parts []Part, finish string, usage *Usage) {
		for _, p := range parts {
			sawThought = sawThought || p.Thought
		}
	}
	if err := PumpStream(strings.NewReader(src), acc, emit); err != nil {
		t.Fatalf("PumpStream: %v", err)
	}
	if sawThought {
		t.Fatal("DropThoughts emitted a thought part")
	}
	parts := acc.FinalParts()
	if len(parts) != 1 {
		t.Fatalf("final parts = %+v", parts)
	}
	if reasoning, ok := DecodeReasoningSignature(parts[0].ThoughtSignature); !ok || reasoning != "hidden reasoning" {
		t.Fatalf("final signature = %q, %v", reasoning, ok)
	}
}

func TestMapFinish(t *testing.T) {
	cases := map[string]string{"length": "MAX_TOKENS", "content_filter": "SAFETY", "stop": "STOP", "": "STOP"}
	for in, want := range cases {
		if got := MapFinish(in); got != want {
			t.Errorf("MapFinish(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestOrEmptyJSON(t *testing.T) {
	cases := map[string]string{"": "{}", "   ": "{}", `{"a":1}`: `{"a":1}`}
	for in, want := range cases {
		if got := OrEmptyJSON(in); got != want {
			t.Errorf("OrEmptyJSON(%q) = %q, want %q", in, got, want)
		}
	}
	if got := OrEmptyJSON("not json"); !strings.Contains(got, "raw") {
		t.Errorf("invalid JSON should be wrapped, got %q", got)
	}
}
