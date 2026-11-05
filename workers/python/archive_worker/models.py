from pydantic import BaseModel, Field


class ArtifactJobRequest(BaseModel):
    job_id: str
    attempt_id: str
    document_id: str


class PortraitValidationRequest(BaseModel):
    url: str
    expected_size: int = Field(default=512, ge=24, le=512)


class SignedRequest(BaseModel):
    kind: str
    method: str
    url: str
    headers: dict[str, str] = Field(default_factory=dict)
    object_key: str
    page_number: int = 0
    filename: str = ""


class DispatchDetails(BaseModel):
    job_id: str
    attempt_id: str
    document_id: str
    job_type: str
    state: str
    source: SignedRequest | None = None
    sources: list[SignedRequest] = Field(default_factory=list)
    outputs: list[SignedRequest] = Field(default_factory=list)


class GeneratedArtifact(BaseModel):
    kind: str
    object_key: str
    mime_type: str
    page_number: int = 1


class TranscriptionSpan(BaseModel):
    ordinal: int
    span_type: str = "visual_line"
    original_transcription: str
    confidence: float | None = None
    page_number: int = 1
    source_geometry: list[list[float]] | None = None


class TextSpan(BaseModel):
    id: str
    ordinal: int
    content: str
    page_number: int | None = None


class ProcessingInput(BaseModel):
    document_id: str
    version_id: str
    source_method: str
    spans: list[TextSpan]


class SuggestionOption(BaseModel):
    text: str
    source: str


class Suggestion(BaseModel):
    type: str
    source_offset: int
    source_length: int
    content_offset: int
    content_length: int
    original_text: str
    suggested_text: str
    confidence: float
    options: list[SuggestionOption] = Field(default_factory=list)


class NormalizedSpan(BaseModel):
    span_id: str
    normalized_content: str
    suggestions: list[Suggestion] = Field(default_factory=list)


class Segment(BaseModel):
    ordinal: int
    first_span_id: str
    last_span_id: str
    content: str
    estimated_token_count: int


class EmbeddingSegment(BaseModel):
    id: str
    ordinal: int
    content: str


class EmbeddingInput(BaseModel):
    document_id: str
    segmentation_run_id: str
    segments: list[EmbeddingSegment]
