// Package karakeepbot implements a Telegram bot that allows users to create
// bookmarks through messages. The bot interacts with the Karakeep API to manage
// bookmarks and handles incoming messages by checking if the chat ID is
// allowed, creating bookmarks, and sending back updated messages with tags.
package karakeepbot

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"slices"
	"strings"
	"time"

	"github.com/Madh93/go-karakeep"
	"github.com/Madh93/karakeepbot/internal/config"
	"github.com/Madh93/karakeepbot/internal/filecompressor"
	"github.com/Madh93/karakeepbot/internal/fileprocessor"
	"github.com/Madh93/karakeepbot/internal/filevalidator"
	"github.com/Madh93/karakeepbot/internal/logging"
	"github.com/Madh93/karakeepbot/internal/validation"
)

// maxTagRetries is the number of times to wait for Karakeep AI tagging to
// complete before proceeding. At 5s per retry, 6 retries = ~30s timeout.
const maxTagRetries = 6

// maxBookmarkTextLength is Karakeep's maximum text bookmark length in UTF-16
// code units (see packages/shared/types/bookmarks.ts in Karakeep).
const maxBookmarkTextLength = 100000

// KarakeepBot represents the bot with its dependencies, including the Karakeep
// client, Telegram bot, logger and other options.
type KarakeepBot struct {
	karakeep       *Karakeep
	telegram       *Telegram
	logger         *logging.Logger
	fileProcessor  *fileprocessor.Processor
	fileValidators map[string]fileprocessor.Validator
	fileCompressor *filecompressor.Compressor
	allowlist      []int64
	threads        []int
	waitInterval   int
}

// New creates a new KarakeepBot instance, initializing the Karakeep and Telegram
// clients.
func New(logger *logging.Logger, config *config.Config) *KarakeepBot {
	// Initialize FileProcessor
	fileProcessor, err := fileprocessor.New(&config.FileProcessor, config.Telegram.ProxyEnabled, config.Telegram.ProxyURL)
	if err != nil {
		logger.Fatal("Failed to create file processor", "error", err)
	}

	// Setup Supported File Validators
	supportedValidators := map[string]fileprocessor.Validator{
		"image/jpeg":      filevalidator.ImageValidator,
		"image/png":       filevalidator.ImageValidator,
		"image/webp":      filevalidator.ImageValidator,
		"application/pdf": filevalidator.PDFValidator,
		"text/markdown":   filevalidator.MarkdownValidator,
	}

	// When no MIME type allowlist is configured, allow every supported type.
	// Otherwise, restrict document handling to the configured types.
	fileValidators := make(map[string]fileprocessor.Validator)
	if len(config.FileProcessor.Mimetypes) == 0 {
		for mimetype, validator := range supportedValidators {
			fileValidators[mimetype] = validator
		}
	} else {
		for _, mimetype := range config.FileProcessor.Mimetypes {
			validator, supported := supportedValidators[mimetype]
			if !supported {
				logger.Fatal("Configuration error: unsupported MIME type configured", "mime_type", mimetype)
			}
			fileValidators[mimetype] = validator
		}
	}

	return &KarakeepBot{
		karakeep:       createKarakeep(logger, &config.Karakeep),
		telegram:       createTelegram(logger, &config.Telegram),
		allowlist:      config.Telegram.Allowlist,
		threads:        config.Telegram.Threads,
		waitInterval:   config.Karakeep.Interval,
		fileProcessor:  fileProcessor,
		fileValidators: fileValidators,
		fileCompressor: filecompressor.New(config.FileProcessor.Compress),
		logger:         logger,
	}
}

// Run starts the bot and handles incoming messages.
func (kb *KarakeepBot) Run() error {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()

	// Set default handler
	kb.telegram.RegisterHandlerMatchFunc(func(*TelegramUpdate) bool { return true }, kb.handler)

	// Start the bot
	kb.telegram.Start(ctx)

	return nil
}

// handler is the main handler for incoming messages. It processes the message
// and sends a response back to the user.
func (kb KarakeepBot) handler(ctx context.Context, _ *Bot, update *TelegramUpdate) {
	if update.Message == nil {
		return
	}

	msg := TelegramMessage(*update.Message)

	// Check if the chat ID is allowed
	if !kb.isChatIdAllowed(msg.Chat.ID) {
		kb.logger.Warn(fmt.Sprintf("Received message from not allowed chat ID. Allowed chats IDs: %v", kb.allowlist), msg.Attrs()...)
		return
	}

	// Check if the thread ID is allowed
	if !kb.isThreadIdAllowed(msg.MessageThreadID) {
		kb.logger.Warn(fmt.Sprintf("Received message from not allowed thread ID. Allowed thread IDs: %v", kb.threads), msg.Attrs()...)
		return
	}

	kb.logger.Debug("Received message from allowed chat ID and allowed thread ID", msg.Attrs()...)

	// Parse the message to get corresponding bookmark type
	kb.logger.Debug("Parsing message to get corresponding bookmark type", msg.Attrs()...)
	b, err := kb.parseMessage(ctx, msg)
	if err != nil {
		kb.logger.Error("Failed to parse message", msg.AttrsWithError(err)...)
		return
	}

	// Create the bookmark
	kb.logger.Debug(fmt.Sprintf("Creating bookmark of type %s", b))
	bookmark, err := kb.karakeep.CreateBookmark(ctx, b)
	if err != nil {
		kb.logger.Error("Failed to create bookmark", "error", err)
		return
	}
	kb.logger.Info("Created bookmark", bookmark.Attrs()...)

	// Enrich bookmark with Telegram origin metadata
	kb.logger.Debug("Enriching bookmark with Telegram origin metadata", bookmark.Attrs()...)
	kb.enrichBookmark(ctx, msg, bookmark)

	// Wait until bookmark tags are updated (with a timeout to avoid hanging on
	// uncrawlable URLs)
	kb.logger.Debug("Waiting for bookmark tags to be updated", bookmark.Attrs()...)
	bookmark, err = kb.waitForTagCompletion(ctx, bookmark)
	if err != nil {
		kb.logger.Error("Failed to wait for bookmark tagging", "error", err)
		return
	}

	// Get hashtags
	hashtags := bookmark.Hashtags()

	// Send back with hashtags
	if msg.Document != nil {
		if msg.isPDFDocument() {
			// Add hashtags to caption and send back the document
			caption := msg.Caption
			if caption != "" {
				caption += "\n\n"
			}
			caption += hashtags

			kb.logger.Debug("Sending updated document with hashtags", msg.Attrs()...)
			if err := kb.telegram.SendDocumentWithCaption(ctx, &msg, msg.Document.FileID, caption); err != nil {
				kb.logger.Error("Failed to send document with caption", msg.AttrsWithError(err)...)
				return
			}
		} else {
			msg.Text = documentSavedText(msg.Document.FileName, hashtags)

			kb.logger.Debug("Sending updated message with hashtags", msg.Attrs()...)
			if err := kb.telegram.SendNewMessage(ctx, &msg); err != nil {
				kb.logger.Error("Failed to send new message", msg.AttrsWithError(err)...)
				return
			}
		}
	} else if msg.Photo != nil {
		// Add hashtags
		caption := msg.Caption + "\n\n" + hashtags

		// Send back the original photo with hashtags as caption
		kb.logger.Debug("Sending updated message with photo and hashtags", msg.Attrs()...)
		if err := kb.telegram.SendPhotoWithCaption(ctx, &msg, msg.Photo[len(msg.Photo)-1].FileID, caption); err != nil {
			kb.logger.Error("Failed to send photo with caption", msg.AttrsWithError(err)...)
			return
		}
	} else {
		// Add hashtags
		msg.Text = msg.Text + "\n\n" + hashtags

		// Send back new message with hashtags
		kb.logger.Debug("Sending updated message with hashtags", msg.Attrs()...)
		if err := kb.telegram.SendNewMessage(ctx, &msg); err != nil {
			kb.logger.Error("Failed to send new message", msg.AttrsWithError(err)...)
			return
		}
	}

	// Delete original message
	kb.logger.Debug("Deleting original message", msg.Attrs()...)
	if err := kb.telegram.DeleteOriginalMessage(ctx, &msg); err != nil {
		kb.logger.Error("Failed to delete original message", msg.AttrsWithError(err)...)
		return
	}

	kb.logger.Info("Updated message", msg.Attrs()...)
}

// isChatIdAllowed checks if the chat ID is allowed to receive messages.
func (kb KarakeepBot) isChatIdAllowed(chatId int64) bool {
	// When no allowlist is provided, all chat IDs are allowed
	if len(kb.allowlist) == 0 {
		return true
	}

	// When the allowlist provided by environment variable is empty, it contains
	// a single element with value 0.
	if len(kb.allowlist) == 1 && kb.allowlist[0] == 0 {
		return true
	}

	return slices.Contains(kb.allowlist, chatId)
}

// isThreadIdAllowed checks if the thread ID is allowed to receive messages.
func (kb KarakeepBot) isThreadIdAllowed(threadId int) bool {
	return len(kb.threads) == 0 || slices.Contains(kb.threads, threadId)
}

// waitForTagCompletion polls the bookmark tagging status until it succeeds,
// fails, or the retry timeout is reached. Returns the updated bookmark.
func (kb *KarakeepBot) waitForTagCompletion(ctx context.Context, bookmark *KarakeepBookmark) (*KarakeepBookmark, error) {
	retries := 0
	for {
		var err error
		bookmark, err = kb.karakeep.RetrieveBookmarkById(ctx, bookmark.Id)
		if err != nil {
			return nil, err
		}
		if *bookmark.TaggingStatus == karakeep.BookmarkTaggingStatusSuccess {
			return bookmark, nil
		}
		if *bookmark.TaggingStatus == karakeep.BookmarkTaggingStatusFailure {
			return nil, fmt.Errorf("bookmark tagging failed")
		}
		retries++
		if retries >= maxTagRetries {
			kb.logger.Warn("Bookmark tagging did not complete within timeout, proceeding anyway", bookmark.Attrs()...)
			return bookmark, nil
		}
		kb.logger.Debug(fmt.Sprintf("Bookmark is still pending, waiting %d seconds before retrying", kb.waitInterval), bookmark.Attrs()...)
		time.Sleep(time.Duration(kb.waitInterval) * time.Second)
	}
}

// parseMessage parses the incoming Telegram message and returns the
// corresponding Bookmark type.
func (kb KarakeepBot) parseMessage(ctx context.Context, msg TelegramMessage) (BookmarkType, error) {
	if msg.Document != nil {
		return kb.handleDocumentMessage(ctx, msg)
	}

	if msg.Photo != nil {
		return kb.handlePhotoMessage(ctx, msg)
	}

	if url := msg.ChannelPostLink(); url != "" {
		lb := NewLinkBookmark(url)
		lb.Title = extractTitle(msg.Text)

		var parts []string
		if text := strings.TrimSpace(msg.Text); text != "" {
			parts = append(parts, text)
		}
		if entityURLs := msg.EntityURLs(); len(entityURLs) > 0 {
			parts = append(parts, "Links:\n"+strings.Join(entityURLs, "\n"))
		}
		if ctxNote := msg.ContextNote(); ctxNote != "" {
			parts = append(parts, ctxNote)
		}
		lb.Note = strings.Join(parts, "\n\n")

		return lb, nil
	}

	if url := msg.ExtractURL(); url != "" {
		return newSimpleLinkBookmark(url, msg), nil
	}

	if validation.ValidateURL(msg.Text) == nil {
		return newSimpleLinkBookmark(msg.Text, msg), nil
	}

	if url := extractEmbeddedURL(msg.Text); url != "" {
		return newSimpleLinkBookmark(url, msg), nil
	}

	if msg.Text != "" {
		tb := NewTextBookmark(msg.Text)
		if ctxNote := msg.ContextNote(); ctxNote != "" {
			tb.Note = ctxNote
		}
		return tb, nil
	}

	return nil, errors.New("unsupported bookmark type")
}

// newSimpleLinkBookmark creates a LinkBookmark from a URL and message, with
// title extracted from the first line and a note combining the message text
// with Telegram origin context.
func newSimpleLinkBookmark(url string, msg TelegramMessage) *LinkBookmark {
	lb := NewLinkBookmark(url)
	lb.Title = extractTitle(msg.Text)
	lb.Note = buildNote(msg.Text, msg.ContextNote())
	return lb
}

// extractTitle returns the first line of text as a title, truncated to 150
// characters to avoid Karakeep limits.
func extractTitle(text string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}
	lines := strings.SplitN(text, "\n", 2)
	title := strings.TrimSpace(lines[0])
	runes := []rune(title)
	if len(runes) > 150 {
		title = string(runes[:150]) + "..."
	}
	return title
}

// buildNote combines the original message text with a context note.
func buildNote(text, contextNote string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return contextNote
	}
	if contextNote == "" {
		return text
	}
	return text + "\n\n" + contextNote
}

// extractEmbeddedURL finds the first http or https URL within arbitrary text.
// Returns empty string if no URL is found.
func extractEmbeddedURL(text string) string {
	words := strings.Fields(text)
	for _, word := range words {
		word = strings.TrimRight(word, ",.!?:;)]}")
		if err := validation.ValidateURL(word); err == nil {
			return word
		}
	}
	return ""
}

// handlePhotoMessage processes a message containing a photo.
func (kb *KarakeepBot) handlePhotoMessage(ctx context.Context, msg TelegramMessage) (bookmark BookmarkType, err error) {
	// Select the largest photo
	photo := msg.Photo[len(msg.Photo)-1]
	kb.logger.Debug("Handling Telegram image", "file_id", photo.FileID, "file_size", photo.FileSize)

	// Get file URL
	fileURL, err := kb.telegram.GetFileURL(ctx, photo.FileID)
	if err != nil {
		kb.logger.Error("Failed to get file URL", msg.AttrsWithError(err)...)
		if replyErr := kb.telegram.SendReply(ctx, &msg, "⚠️ Failed to process image from Telegram servers, try again later"); replyErr != nil {
			kb.logger.Error("Failed to send reply to user", "reply_error", replyErr)
		}
		return nil, errors.New("couldn't get file URL")
	}

	// Download file. NOTE: Telegram Photo does not have mime type info. We can't use any validator.
	filePath, mimeType, err := kb.fileProcessor.Process(fileURL, nil)
	if err != nil {
		kb.logger.Error("Failed to process image", msg.AttrsWithError(err)...)
		if replyErr := kb.telegram.SendReply(ctx, &msg, "⚠️ Failed to process image"); replyErr != nil {
			kb.logger.Error("Failed to send reply to user", "reply_error", replyErr)
		}
		return nil, errors.New("couldn't process image")
	}
	defer func() {
		if cleanupErr := kb.fileProcessor.Cleanup(filePath); cleanupErr != nil {
			kb.logger.Error("Failed to cleanup temporary file", "path", filePath, "error", cleanupErr)
			if err == nil {
				err = cleanupErr
			}
		}
	}()

	kb.logger.Debug("Detected MIME type", "mime_type", mimeType)

	// Upload asset to Karakeep
	asset, err := kb.karakeep.CreateAsset(ctx, filePath, mimeType)
	if err != nil {
		kb.logger.Error("Failed to upload asset", msg.AttrsWithError(err)...)
		if replyErr := kb.telegram.SendReply(ctx, &msg, "⚠️ Failed to upload asset to Karakeep"); replyErr != nil {
			kb.logger.Error("Failed to send reply to user", "reply_error", replyErr)
		}
		return nil, errors.New("couldn't upload asset")
	}

	kb.logger.Debug("Asset uploaded successfully", "asset_id", asset.AssetId)

	// Get note from caption and append Telegram origin context
	note := strings.TrimSpace(msg.Caption)
	ab := NewAssetBookmark(asset.AssetId, ImageAssetType, note)
	if ctxNote := msg.ContextNote(); ctxNote != "" {
		if ab.Note != "" {
			ab.Note += "\n\n" + ctxNote
		} else {
			ab.Note = ctxNote
		}
	}
	return ab, nil
}

// handleDocumentMessage processes a message containing a document.
func (kb *KarakeepBot) handleDocumentMessage(ctx context.Context, msg TelegramMessage) (BookmarkType, error) {
	doc := msg.Document
	if doc == nil {
		return nil, errors.New("message has no document")
	}

	kb.logger.Debug("Handling Telegram document", "file_id", doc.FileID, "file_name", doc.FileName, "mime_type", doc.MimeType, "file_size", doc.FileSize)

	switch {
	case msg.isPDFDocument():
		return kb.handlePDFDocument(ctx, msg)
	case msg.isMarkdownDocument():
		return kb.handleMarkdownDocument(ctx, msg)
	default:
		kb.sendErrorReply(ctx, &msg, "⚠️ Unsupported document type. Only PDF and Markdown (.md) files are supported.")
		return nil, fmt.Errorf("unsupported document type: %s (%s)", doc.FileName, doc.MimeType)
	}
}

// handlePDFDocument downloads, optionally compresses, and uploads a PDF document
// as a Karakeep asset bookmark.
func (kb *KarakeepBot) handlePDFDocument(ctx context.Context, msg TelegramMessage) (bookmark BookmarkType, err error) {
	doc := msg.Document
	validator, allowed := kb.fileValidators["application/pdf"]
	if !allowed {
		kb.sendErrorReply(ctx, &msg, "⚠️ PDF bookmarks are disabled in this bot's configuration")
		return nil, errors.New("PDF MIME type is not enabled")
	}

	fileURL, err := kb.telegram.GetFileURL(ctx, doc.FileID)
	if err != nil {
		kb.logger.Error("Failed to get file URL", msg.AttrsWithError(err)...)
		kb.sendErrorReply(ctx, &msg, "⚠️ Failed to process PDF from Telegram servers, try again later")
		return nil, errors.New("couldn't get file URL")
	}

	filePath, mimeType, err := kb.fileProcessor.Process(fileURL, validator)
	if err != nil {
		kb.logger.Error("Failed to process PDF", msg.AttrsWithError(err)...)
		kb.sendErrorReply(ctx, &msg, "⚠️ Failed to process PDF")
		return nil, errors.New("couldn't process PDF")
	}
	defer func() {
		if cleanupErr := kb.fileProcessor.Cleanup(filePath); cleanupErr != nil {
			kb.logger.Error("Failed to cleanup temporary file", "path", filePath, "error", cleanupErr)
			if err == nil {
				err = cleanupErr
			}
		}
	}()

	kb.logger.Debug("Detected MIME type", "mime_type", mimeType)

	if kb.fileCompressor != nil {
		compressed, compressErr := kb.fileCompressor.CompressPDF(filePath)
		if compressErr != nil {
			kb.logger.Warn("Failed to compress PDF, uploading original", "error", compressErr)
		} else if compressed {
			kb.logger.Info("Compressed PDF before upload")
		}
	}

	fileName := strings.TrimSpace(doc.FileName)
	if fileName == "" {
		fileName = "document.pdf"
	}

	asset, err := kb.karakeep.CreateAssetWithFileName(ctx, filePath, fileName, mimeType)
	if err != nil {
		kb.logger.Error("Failed to upload asset", msg.AttrsWithError(err)...)
		kb.sendErrorReply(ctx, &msg, "⚠️ Failed to upload PDF to Karakeep")
		return nil, errors.New("couldn't upload asset")
	}

	kb.logger.Debug("Asset uploaded successfully", "asset_id", asset.AssetId)

	note := buildNote(msg.Caption, msg.ContextNote())
	ab := NewDocumentAssetBookmark(asset.AssetId, PdfAssetType, fileName, note)
	return ab, nil
}

// handleMarkdownDocument downloads a Markdown document and stores its content
// as a Karakeep text bookmark.
func (kb *KarakeepBot) handleMarkdownDocument(ctx context.Context, msg TelegramMessage) (bookmark BookmarkType, err error) {
	doc := msg.Document
	validator, allowed := kb.fileValidators["text/markdown"]
	if !allowed {
		kb.sendErrorReply(ctx, &msg, "⚠️ Markdown bookmarks are disabled in this bot's configuration")
		return nil, errors.New("markdown MIME type is not enabled")
	}

	fileURL, err := kb.telegram.GetFileURL(ctx, doc.FileID)
	if err != nil {
		kb.logger.Error("Failed to get file URL", msg.AttrsWithError(err)...)
		kb.sendErrorReply(ctx, &msg, "⚠️ Failed to process Markdown file from Telegram servers, try again later")
		return nil, errors.New("couldn't get file URL")
	}

	filePath, _, err := kb.fileProcessor.Process(fileURL, validator)
	if err != nil {
		kb.logger.Error("Failed to process Markdown file", msg.AttrsWithError(err)...)
		kb.sendErrorReply(ctx, &msg, "⚠️ Failed to process Markdown file")
		return nil, errors.New("couldn't process Markdown file")
	}
	defer func() {
		if cleanupErr := kb.fileProcessor.Cleanup(filePath); cleanupErr != nil {
			kb.logger.Error("Failed to cleanup temporary file", "path", filePath, "error", cleanupErr)
			if err == nil {
				err = cleanupErr
			}
		}
	}()

	data, err := os.ReadFile(filePath)
	if err != nil {
		kb.logger.Error("Failed to read Markdown file", msg.AttrsWithError(err)...)
		kb.sendErrorReply(ctx, &msg, "⚠️ Failed to read Markdown file")
		return nil, errors.New("couldn't read Markdown file")
	}

	content := string(data)
	if textLength(content) > maxBookmarkTextLength {
		kb.sendErrorReply(ctx, &msg, fmt.Sprintf("⚠️ Markdown file is too large for a Karakeep note (max %d characters)", maxBookmarkTextLength))
		return nil, fmt.Errorf("markdown file exceeds Karakeep text bookmark limit of %d characters", maxBookmarkTextLength)
	}

	tb := NewTextBookmark(content)
	tb.Note = buildMarkdownNote(doc.FileName, msg.Caption, msg.ContextNote())
	kb.logger.Debug("Prepared Markdown text bookmark", "characters", textLength(content))
	return tb, nil
}

// sendErrorReply sends a user-facing error reply, logging any failure to send it.
func (kb *KarakeepBot) sendErrorReply(ctx context.Context, msg *TelegramMessage, text string) {
	if err := kb.telegram.SendReply(ctx, msg, text); err != nil {
		kb.logger.Error("Failed to send reply to user", msg.AttrsWithError(err)...)
	}
}

// documentSavedText builds the confirmation message sent after a non-PDF
// document (Markdown) is saved as a text bookmark.
func documentSavedText(fileName, hashtags string) string {
	name := strings.TrimSpace(fileName)
	if name == "" {
		name = "Markdown document"
	}
	if hashtags == "" {
		return "📝 " + name
	}
	return fmt.Sprintf("📝 %s\n\n%s", name, hashtags)
}

// buildMarkdownNote builds the note attached to a Markdown text bookmark.
func buildMarkdownNote(fileName, caption, contextNote string) string {
	var parts []string
	if name := strings.TrimSpace(fileName); name != "" {
		parts = append(parts, "📝 "+name)
	}
	if caption := strings.TrimSpace(caption); caption != "" {
		parts = append(parts, caption)
	}
	if contextNote = strings.TrimSpace(contextNote); contextNote != "" {
		parts = append(parts, contextNote)
	}
	return strings.Join(parts, "\n\n")
}

// textLength returns the length of a string in UTF-16 code units, matching
// JavaScript's String.length used by Karakeep's schema validation.
func textLength(s string) int {
	length := 0
	for _, r := range s {
		if r > 0xFFFF {
			length += 2
		} else {
			length++
		}
	}
	return length
}
