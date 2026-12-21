package component

import (
	"testing"

	"ragflow/internal/ingestion/component/schema"
)

func TestPipelineModelReferences(t *testing.T) {
	for ref, want := range map[string]string{"__default__": "", "pinned": "pinned", "": ""} {
		node, err := NewExtractorComponent(map[string]any{"llm_id": ref})
		if err != nil {
			t.Fatal(err)
		}
		extractor := node.(*ExtractorComponent)
		if got := extractor.resolveInputs(nil).llmID; got != want {
			t.Errorf("extractor %q resolved to %q", ref, got)
		}
		if got := extractor.resolveInputs(map[string]any{"llm_id": schema.DefaultModel}).llmID; got != "" {
			t.Errorf("extractor default override resolved to %q", got)
		}
		vlm := map[string]any{"llm_id": ref}
		parser, err := NewParserComponent(map[string]any{"vlm": vlm})
		if err != nil {
			t.Fatal(err)
		}
		if got := parser.(*ParserComponent).vision.modelID; got != want {
			t.Errorf("vision %q resolved to %q", ref, got)
		}
		if got := configuredAudioModelID(schema.ParserSetup{"vlm": vlm}); got != want {
			t.Errorf("audio %q resolved to %q", ref, got)
		}
	}
}
