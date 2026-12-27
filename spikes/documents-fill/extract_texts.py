"""Run inside the Paperless study container's Django shell, read only: the text every arm reads, as JSON on stdout."""
import json
from documents.models import Document

out = [{"file": d.original_filename, "content": d.content, "suggestion_content": d.suggestion_content,
        "paperless_date": str(d.created)[:10], "date_suggestions": None} for d in Document.objects.order_by("pk")]
print("JSON:" + json.dumps(out, ensure_ascii=False))
