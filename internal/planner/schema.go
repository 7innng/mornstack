package planner

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"

	"github.com/7innng/mornstack/internal/model"
)

const Schema = `{
  "type": "object",
  "additionalProperties": false,
  "required": ["project_summary", "tasks", "questions", "dispositions", "carriedTaskUpdates", "updatedProjectNotes", "profileUpdates"],
  "properties": {
    "project_summary": {"type": "string"},
    "tasks": {"type": "array", "items": {
      "type": "object", "additionalProperties": false,
      "required": ["id", "title", "prompt", "sourceIds", "imageIds", "dependencyIds", "replacesCarriedIds", "relatedTasks", "evidence"],
      "properties": {
        "id": {"type": "string"}, "title": {"type": "string"}, "prompt": {"type": "string"},
        "sourceIds": {"type": "array", "items": {"type": "string"}},
        "imageIds": {"type": "array", "items": {"type": "string"}},
        "dependencyIds": {"type": "array", "items": {"type": "string"}},
        "replacesCarriedIds": {"type": "array", "items": {"type": "string"}},
        "relatedTasks": {"type": "array", "items": {
          "type": "object", "additionalProperties": false,
          "required": ["taskId", "reason"],
          "properties": {"taskId": {"type": "string"}, "reason": {"type": "string"}}
        }},
        "evidence": {"type": "array", "items": {
          "type": "object", "additionalProperties": false,
          "required": ["path", "line", "note"],
          "properties": {"path": {"type": "string"}, "line": {"type": "integer"}, "note": {"type": "string"}}
        }}
      }
    }},
    "questions": {"type": "array", "items": {
      "type": "object", "additionalProperties": false,
      "required": ["id", "question", "basis", "options", "sourceIds", "blockedTaskIds"],
      "properties": {
        "id": {"type": "string"}, "question": {"type": "string"},
        "basis": {"type": "string"},
        "options": {"type": "array", "items": {"type": "string"}},
        "sourceIds": {"type": "array", "items": {"type": "string"}},
        "blockedTaskIds": {"type": "array", "items": {"type": "string"}}
      }
    }},
    "dispositions": {"type": "array", "items": {
      "type": "object", "additionalProperties": false,
      "required": ["todoId", "taskIds", "questionIds"],
      "properties": {
        "todoId": {"type": "string"},
        "taskIds": {"type": "array", "items": {"type": "string"}},
        "questionIds": {"type": "array", "items": {"type": "string"}}
      }
    }},
    "carriedTaskUpdates": {"type": "array", "items": {
      "type": "object", "additionalProperties": false,
      "required": ["id", "addDependencyIds", "removeDependencyIds"],
      "properties": {
        "id": {"type": "string"},
        "addDependencyIds": {"type": "array", "items": {"type": "string"}},
        "removeDependencyIds": {"type": "array", "items": {"type": "string"}}
      }
    }},
    "updatedProjectNotes": {"type": "string"},
    "profileUpdates": {
      "type": "object",
      "additionalProperties": false,
      "required": ["modules", "uiKeywords", "knowledge"],
      "properties": {
        "modules": {"type": "array", "items": {
          "type": "object", "additionalProperties": false,
          "required": ["name", "area", "keywords"],
          "properties": {
            "name": {"type": "string"},
            "area": {"type": "string"},
            "keywords": {"type": "array", "items": {"type": "string"}}
          }
        }},
        "uiKeywords": {"type": "array", "items": {"type": "string"}},
        "knowledge": {"type": "array", "items": {"type": "string"}}
      }
    }
  }
}`

type response struct {
	Summary             string                    `json:"project_summary"`
	Tasks               []responseTask            `json:"tasks"`
	Questions           []model.Question          `json:"questions"`
	Dispositions        []model.Disposition       `json:"dispositions"`
	CarriedTaskUpdates  []model.CarriedTaskUpdate `json:"carriedTaskUpdates"`
	UpdatedProjectNotes string                    `json:"updatedProjectNotes"`
	ProfileUpdates      *model.ProfileLearning    `json:"profileUpdates"`
}

type responseTask struct {
	ID                 string                 `json:"id"`
	Title              string                 `json:"title"`
	Prompt             string                 `json:"prompt"`
	SourceIDs          []string               `json:"sourceIds"`
	ImageIDs           []string               `json:"imageIds"`
	DependencyIDs      []string               `json:"dependencyIds"`
	ReplacesCarriedIDs []string               `json:"replacesCarriedIds"`
	RelatedTasks       []model.RelatedTaskRef `json:"relatedTasks"`
	Evidence           []model.Evidence       `json:"evidence"`
}

func Decode(data []byte) (model.Plan, error) {
	var wire response
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&wire); err != nil {
		return model.Plan{}, invalid("The planner returned invalid JSON.")
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return model.Plan{}, invalid("The planner returned more than one JSON value.")
	}
	if wire.Tasks == nil || wire.Questions == nil || wire.Dispositions == nil {
		return model.Plan{}, invalid("The planner omitted a required result collection.")
	}
	tasks := make([]model.Task, 0, len(wire.Tasks))
	for _, t := range wire.Tasks {
		tasks = append(tasks, model.Task{
			ID: t.ID, Title: t.Title, Prompt: t.Prompt, SourceIDs: t.SourceIDs,
			ImageIDs: t.ImageIDs, DependencyIDs: t.DependencyIDs,
			ReplacesCarriedIDs: t.ReplacesCarriedIDs, RelatedTasks: t.RelatedTasks, Evidence: t.Evidence,
		})
	}
	return model.Plan{
		ProjectSummary:      wire.Summary,
		Tasks:               tasks,
		Questions:           wire.Questions,
		Dispositions:        wire.Dispositions,
		CarriedTaskUpdates:  wire.CarriedTaskUpdates,
		UpdatedProjectNotes: wire.UpdatedProjectNotes,
		ProfileUpdates:      wire.ProfileUpdates,
	}, nil
}
