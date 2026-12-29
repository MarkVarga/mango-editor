package mentor

// SchemaJSON returns the machine-readable JSON Schema for Mango Mentor guide
// files (printed by `mg --mentor-schema`).
func SchemaJSON() string {
	return `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "title": "Mango Mentor Guide",
  "description": "Guided-coding plan with ordered marks placed in codebase files by an AI mentor without modifying source files.",
  "type": "object",
  "required": ["version", "id", "title", "marks"],
  "additionalProperties": false,
  "properties": {
    "version": {
      "type": "integer",
      "const": 1,
      "description": "Schema version (always 1)."
    },
    "id": {
      "type": "string",
      "minLength": 1,
      "description": "Stable slug identifier for this guide (e.g. 'add-rate-limiter')."
    },
    "title": {
      "type": "string",
      "minLength": 1,
      "description": "Short human-readable guide title."
    },
    "summary": {
      "type": "string",
      "description": "High-level overview of what the user is implementing."
    },
    "strictness": {
      "type": "string",
      "enum": ["nudge", "balanced", "detailed"],
      "default": "balanced",
      "description": "How detailed instructions and hints should be."
    },
    "tone": {
      "type": "string",
      "description": "Optional mentor voice/persona override (default: warm, side-by-side pair programming with zero lecturing)."
    },
    "marks": {
      "type": "array",
      "minItems": 1,
      "items": {
        "type": "object",
        "required": ["id", "order", "file", "line", "title", "instructions"],
        "additionalProperties": false,
        "properties": {
          "id": {
            "type": "string",
            "minLength": 1,
            "description": "Unique mark ID within this guide (e.g. 'm1', 'm2')."
          },
          "order": {
            "type": "integer",
            "minimum": 1,
            "description": "1-based display order of the step."
          },
          "file": {
            "type": "string",
            "minLength": 1,
            "description": "Workspace-relative path using forward slashes (e.g. 'internal/server/router.go')."
          },
          "line": {
            "type": "integer",
            "minimum": 1,
            "description": "1-based starting line number in file."
          },
          "endLine": {
            "type": "integer",
            "minimum": 1,
            "description": "Optional 1-based ending line number (>= line)."
          },
          "anchorText": {
            "type": "string",
            "description": "Short verbatim snippet from 'line' used to fuzzy-reanchor if the file changes externally."
          },
          "title": {
            "type": "string",
            "minLength": 1,
            "description": "Short step title shown in the mark popup and picker."
          },
          "instructions": {
            "type": "string",
            "minLength": 1,
            "description": "Concise Markdown instructions explaining what to implement and why."
          },
          "hints": {
            "type": "array",
            "items": { "type": "string" },
            "description": "Optional progressive hints revealed one at a time via 'h'."
          },
          "acceptance": {
            "type": "string",
            "description": "Optional short checklist or verification criteria for this step."
          }
        }
      }
    }
  }
}
`
}
