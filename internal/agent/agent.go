package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/cloudwego/eino-ext/components/model/openai"
	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/components/tool/utils"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"

	"eino-weather-agent/internal/weather"
)

type Service struct {
	runner   *adk.Runner
	sessions *sessionStore
}

type Event struct {
	Type    string `json:"type"`
	Content string `json:"content,omitempty"`
	Error   string `json:"error,omitempty"`
}

type Config struct {
	APIKey  string
	Model   string
	BaseURL string
}

func NewService(ctx context.Context, cfg Config, weatherClient *weather.Client) (*Service, error) {
	if strings.TrimSpace(cfg.APIKey) == "" {
		return nil, errors.New("DEEPSEEK_API_KEY is required")
	}
	if strings.TrimSpace(cfg.Model) == "" {
		cfg.Model = "deepseek-v4-flash"
	}
	if strings.TrimSpace(cfg.BaseURL) == "" {
		cfg.BaseURL = "https://api.deepseek.com"
	}

	temp := float32(0.6)
	chatModel, err := openai.NewChatModel(ctx, &openai.ChatModelConfig{
		APIKey:      cfg.APIKey,
		Model:       cfg.Model,
		BaseURL:     cfg.BaseURL,
		Temperature: &temp,
		Timeout:     90 * time.Second,
	})
	if err != nil {
		return nil, fmt.Errorf("create deepseek chat model: %w", err)
	}

	weatherTool, err := utils.InferTool("get_current_weather", "Get current weather by city name or latitude/longitude.", func(ctx context.Context, in *weather.Query) (*weather.Report, error) {
		return weatherClient.Current(ctx, *in)
	})
	if err != nil {
		return nil, fmt.Errorf("create weather tool: %w", err)
	}

	weatherAgent, err := adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		Name:        "WeatherBroadcaster",
		Description: "A Chinese weather broadcast agent with real-time weather tool access.",
		Instruction: strings.TrimSpace(`你是一个智能天气播报 Agent。
你必须用中文回答，风格简洁、准确、有生活感。
当用户询问天气、出行、穿衣、运动、洗车、通勤、空气体感或天气播报时，优先调用 get_current_weather 获取实时天气。
如果用户没有提供城市或经纬度，就根据上下文追问地点；如果工具返回了天气数据，基于数据给出播报和建议，不要编造不存在的天气指标。`),
		Model: chatModel,
		ToolsConfig: adk.ToolsConfig{
			ToolsNodeConfig: compose.ToolsNodeConfig{
				Tools: []tool.BaseTool{weatherTool},
			},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("create eino agent: %w", err)
	}

	return &Service{
		runner: adk.NewRunner(ctx, adk.RunnerConfig{
			Agent:           weatherAgent,
			EnableStreaming: true,
		}),
		sessions: &sessionStore{messages: map[string][]*schema.Message{}},
	}, nil
}

func ConfigFromEnv() Config {
	return Config{
		APIKey:  os.Getenv("DEEPSEEK_API_KEY"),
		Model:   firstNonEmpty(os.Getenv("DEEPSEEK_MODEL"), "deepseek-v4-flash"),
		BaseURL: firstNonEmpty(os.Getenv("DEEPSEEK_BASE_URL"), "https://api.deepseek.com"),
	}
}

func (s *Service) ModelName() string {
	return ConfigFromEnv().Model
}

func (s *Service) ChatStream(ctx context.Context, sessionID, input string, emit func(Event) error) error {
	sessionID = strings.TrimSpace(sessionID)
	input = strings.TrimSpace(input)
	if sessionID == "" {
		return errors.New("session_id is required")
	}
	if input == "" {
		return errors.New("message is required")
	}

	messages := s.sessions.get(sessionID)
	messages = append(messages, schema.UserMessage(input))
	iter := s.runner.Run(ctx, messages)

	var assistant strings.Builder
	for {
		event, ok := iter.Next()
		if !ok {
			break
		}
		if event.Err != nil {
			return event.Err
		}
		if event.Output == nil || event.Output.MessageOutput == nil {
			continue
		}
		output := event.Output.MessageOutput
		if output.Message != nil {
			if output.Message.Role == schema.Assistant && output.Message.Content != "" {
				assistant.WriteString(output.Message.Content)
				if err := emit(Event{Type: "message", Content: output.Message.Content}); err != nil {
					return err
				}
			}
			continue
		}
		if output.MessageStream != nil {
			if err := consumeStream(ctx, output.MessageStream, &assistant, emit); err != nil {
				return err
			}
		}
	}

	final := strings.TrimSpace(assistant.String())
	if final != "" {
		messages = append(messages, schema.AssistantMessage(final, nil))
		s.sessions.set(sessionID, messages)
	}
	return emit(Event{Type: "done"})
}

func (s *Service) Reset(sessionID string) {
	s.sessions.reset(sessionID)
}

func consumeStream(ctx context.Context, stream *schema.StreamReader[*schema.Message], assistant *strings.Builder, emit func(Event) error) error {
	defer stream.Close()
	for {
		chunk, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		if chunk.Role == schema.Assistant && chunk.Content != "" {
			assistant.WriteString(chunk.Content)
			if err := emit(Event{Type: "delta", Content: chunk.Content}); err != nil {
				return err
			}
		}
	}
}

type sessionStore struct {
	mu       sync.Mutex
	messages map[string][]*schema.Message
}

func (s *sessionStore) get(id string) []*schema.Message {
	s.mu.Lock()
	defer s.mu.Unlock()
	src := s.messages[id]
	out := make([]*schema.Message, len(src))
	copy(out, src)
	return out
}

func (s *sessionStore) set(id string, messages []*schema.Message) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(messages) > 24 {
		messages = messages[len(messages)-24:]
	}
	out := make([]*schema.Message, len(messages))
	copy(out, messages)
	s.messages[id] = out
}

func (s *sessionStore) reset(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.messages, id)
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}
