package objectstore

// PreviewsPrefix holds the pictures drawn from an identity's documents, in its own bucket. Aura
// draws them and can draw them again, so the prefix is a reserved one: the file manager hides it
// (internal/assets/browser.go), the ingest skips it (services/ingest/source.py), and a write under
// it wakes no ingest run (RecordChange).
const PreviewsPrefix = ".aura-previews/"

// previewRecipe is the version of how a picture is drawn. A new one leaves the old pictures
// behind, and the trash sweep removes them.
const previewRecipe = "v1"

// DocumentPreviewKey names the picture of the content with this SHA-256, whatever the document is
// called and wherever it lies.
func DocumentPreviewKey(contentSHA256 string) string {
	return PreviewsPrefix + previewRecipe + "/" + contentSHA256 + ".png"
}
