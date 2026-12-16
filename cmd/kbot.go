package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/spf13/cobra"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	telebot "gopkg.in/telebot.v3"
)

var (
	// Токен Telegram-бота
	TeleToken = os.Getenv("TELE_TOKEN")
)

type logEntry struct {
	Level   string `json:"level"`
	Msg     string `json:"msg"`
	Payload string `json:"payload"`
	Text    string `json:"text"`
	TraceID string `json:"traceID"`
}

func logWithTrace(level, msg, payload, text, traceID string) {
	entry, _ := json.Marshal(logEntry{
		Level:   level,
		Msg:     msg,
		Payload: payload,
		Text:    text,
		TraceID: traceID,
	})
	fmt.Println(string(entry))
}

var kbotCmd = &cobra.Command{
	Use:     "kbot",
	Aliases: []string{"start"},
	Short:   "Запуск Telegram-бота kbot",
	Long:    `Запускає Telegram-бота kbot з підтримкою метрик та трейсингу OpenTelemetry.`,

	Run: func(cmd *cobra.Command, args []string) {
		ctx := context.Background()

		// Ініціалізація OpenTelemetry
		shutdown, err := initOtel(ctx)
		if err != nil {
			log.Printf("Попередження: не вдалося ініціалізувати OpenTelemetry: %v", err)
		} else {
			defer shutdown(ctx)
		}

		meter := otel.Meter("kbot")
		msgCounter, _ := meter.Int64Counter(
			"kbot_messages_total",
			metric.WithDescription("Загальна кількість оброблених повідомлень Telegram"),
		)
		tracer := otel.Tracer("kbot")

		fmt.Printf("kbot %s started\n", appVersion)

		kbot, err := telebot.NewBot(telebot.Settings{
			URL:    "",
			Token:  TeleToken,
			Poller: &telebot.LongPoller{Timeout: 10 * time.Second},
		})

		if err != nil {
			log.Fatalf("Перевірте змінну середовища TELE_TOKEN. %s", err)
			return
		}

		kbot.Handle(telebot.OnText, func(m telebot.Context) error {
			// Створюємо кореневий спан для вхідного повідомлення
			spanCtx, span := tracer.Start(context.Background(), "handle_text_message")
			defer span.End()

			traceID := span.SpanContext().TraceID().String()
			payload := m.Message().Payload
			text := m.Text()

			span.SetAttributes(
				attribute.String("telegram.text", text),
				attribute.String("telegram.payload", payload),
			)

			// Збільшуємо лічильник метрик
			msgCounter.Add(spanCtx, 1, metric.WithAttributes(attribute.String("payload", payload)))

			// Логуємо у stdout у JSON-форматі з TraceID
			logWithTrace("info", "received message", payload, text, traceID)

			switch payload {
			case "hello":
				_, replySpan := tracer.Start(spanCtx, "send_hello_reply")
				err = m.Send(fmt.Sprintf("Hello I'm Kbot %s! (TraceID: %s)", appVersion, traceID))
				replySpan.End()
			}

			return err
		})

		kbot.Start()
	},
}

func init() {
	rootCmd.AddCommand(kbotCmd)
}
