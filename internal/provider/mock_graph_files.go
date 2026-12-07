package provider

import (
	"encoding/json"
	"os"
	"path"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/cloudwego/eino/schema"
)

// The browser test explicitly selects a private offline model. Ordinary
// mock conversations keep their worker and transcript fixtures.
func mockGraphFiles(model string) mockScript {
	if model == "" || model != os.Getenv("ZWAI_MOCK_GRAPH_FILE_MODEL") {
		return nil
	}
	return func(step int, _ []*schema.Message) *schema.Message {
		const processFile = "working-notes.md"
		fileCall := func(id, name, file string) schema.ToolCall {
			args := map[string]string{"file_path": file}
			if name == "write" {
				args["content"] = "Recorded observations.\n"
			}
			raw, _ := json.Marshal(args)
			return call(id, name, string(raw))
		}
		switch step {
		case 1:
			return schema.AssistantMessage("", []schema.ToolCall{fileCall("working-write", "write", processFile)})
		case 2:
			return schema.AssistantMessage("", []schema.ToolCall{fileCall("working-read", "read", processFile)})
		case 3:
			return schema.AssistantMessage("", []schema.ToolCall{
				fileCall("deliver-summary", "write", path.Join("..", config.TaskResults, "summary.md")),
				fileCall("deliver-sources", "write", path.Join("..", config.TaskResults, "sources.md")),
			})
		default:
			return schema.AssistantMessage("The requested files are ready.", nil)
		}
	}
}
