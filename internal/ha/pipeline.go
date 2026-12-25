/*
Copyright 2025 The HolyBitsLLC Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package ha

import (
	"context"
	"errors"
	"fmt"
)

// AssistPipeline is a Home Assistant Assist pipeline as reported by
// assist_pipeline/pipeline/list.
type AssistPipeline struct {
	ID                   string  `json:"id"`
	Name                 string  `json:"name"`
	Language             string  `json:"language"`
	ConversationEngine   string  `json:"conversation_engine"`
	ConversationLanguage string  `json:"conversation_language"`
	STTEngine            *string `json:"stt_engine"`
	STTLanguage          *string `json:"stt_language"`
	TTSEngine            *string `json:"tts_engine"`
	TTSLanguage          *string `json:"tts_language"`
	TTSVoice             *string `json:"tts_voice"`
	WakeWordEntity       *string `json:"wake_word_entity"`
	WakeWordID           *string `json:"wake_word_id"`
	PreferLocalIntents   bool    `json:"prefer_local_intents"`
}

// AssistPipelineFields holds the writable fields of a pipeline. Home Assistant
// requires every field on create and update; nil optional fields are sent as
// JSON null.
type AssistPipelineFields struct {
	Name                 string
	Language             string
	ConversationEngine   string
	ConversationLanguage string
	STTEngine            *string
	STTLanguage          *string
	TTSEngine            *string
	TTSLanguage          *string
	TTSVoice             *string
	WakeWordEntity       *string
	WakeWordID           *string
	PreferLocalIntents   bool
}

func (f AssistPipelineFields) params() map[string]any {
	return map[string]any{
		"name":                  f.Name,
		"language":              f.Language,
		"conversation_engine":   f.ConversationEngine,
		"conversation_language": f.ConversationLanguage,
		"stt_engine":            f.STTEngine,
		"stt_language":          f.STTLanguage,
		"tts_engine":            f.TTSEngine,
		"tts_language":          f.TTSLanguage,
		"tts_voice":             f.TTSVoice,
		"wake_word_entity":      f.WakeWordEntity,
		"wake_word_id":          f.WakeWordID,
		"prefer_local_intents":  f.PreferLocalIntents,
	}
}

// ListAssistPipelines returns every pipeline and the preferred pipeline ID.
func (c *Client) ListAssistPipelines(ctx context.Context) ([]AssistPipeline, string, error) {
	var result struct {
		Pipelines []AssistPipeline `json:"pipelines"`
		Preferred string           `json:"preferred_pipeline"`
	}
	if err := c.WSCommand(ctx, "assist_pipeline/pipeline/list", nil, &result); err != nil {
		return nil, "", fmt.Errorf("cannot list Assist pipelines: %w", err)
	}
	return result.Pipelines, result.Preferred, nil
}

// CreateAssistPipeline creates a pipeline and returns it including its ID.
func (c *Client) CreateAssistPipeline(ctx context.Context, fields AssistPipelineFields) (*AssistPipeline, error) {
	var p AssistPipeline
	if err := c.WSCommand(ctx, "assist_pipeline/pipeline/create", fields.params(), &p); err != nil {
		return nil, fmt.Errorf("cannot create Assist pipeline: %w", err)
	}
	if p.ID == "" {
		return nil, fmt.Errorf("cannot create Assist pipeline: Home Assistant returned no pipeline id")
	}
	return &p, nil
}

// UpdateAssistPipeline replaces all writable fields of the pipeline with id.
func (c *Client) UpdateAssistPipeline(ctx context.Context, id string, fields AssistPipelineFields) (*AssistPipeline, error) {
	params := fields.params()
	params["pipeline_id"] = id
	var p AssistPipeline
	if err := c.WSCommand(ctx, "assist_pipeline/pipeline/update", params, &p); err != nil {
		return nil, fmt.Errorf("cannot update Assist pipeline %s: %w", id, err)
	}
	return &p, nil
}

// DeleteAssistPipeline deletes the pipeline with id. A missing pipeline is not
// an error. Deleting the preferred pipeline returns an error wrapping
// ErrPreferredPipeline.
func (c *Client) DeleteAssistPipeline(ctx context.Context, id string) error {
	err := c.WSCommand(ctx, "assist_pipeline/pipeline/delete", map[string]any{"pipeline_id": id}, nil)
	if err == nil {
		return nil
	}
	var wsErr *WSError
	if errors.As(err, &wsErr) {
		switch wsErr.Code {
		case "not_found":
			return nil
		case "not_allowed":
			return fmt.Errorf("%w: pipeline %s: %w", ErrPreferredPipeline, id, err)
		}
	}
	return fmt.Errorf("cannot delete Assist pipeline %s: %w", id, err)
}

// SetPreferredAssistPipeline makes the pipeline with id the preferred pipeline.
func (c *Client) SetPreferredAssistPipeline(ctx context.Context, id string) error {
	if err := c.WSCommand(ctx, "assist_pipeline/pipeline/set_preferred", map[string]any{"pipeline_id": id}, nil); err != nil {
		return fmt.Errorf("cannot set preferred Assist pipeline %s: %w", id, err)
	}
	return nil
}
