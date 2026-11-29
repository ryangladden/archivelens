"""Provider-specific request controls for model reasoning."""

REASONING_LEVELS = frozenset({"none", "low", "medium", "high"})
REASONING_LEVEL_TASKS = frozenset({
    "normalization",
    "discovery_interpretation",
    "ocr_correction",
    "ocr_person_suggestions",
})


def ollama_think_value(level: str) -> bool | str:
    if not isinstance(level, str) or level not in REASONING_LEVELS:
        raise ValueError("unsupported reasoning level")
    return False if level == "none" else level


def openai_chat_reasoning_fields(level: str, *, llama_cpp: bool = False) -> dict[str, object]:
    if not isinstance(level, str) or level not in REASONING_LEVELS:
        raise ValueError("unsupported reasoning level")
    fields: dict[str, object] = {"reasoning_effort": level}
    if llama_cpp:
        # llama.cpp exposes Qwen's thinking template as a boolean; the
        # reasoning_effort field also carries the requested level to compatible
        # OpenAI-style gateways that implement finer-grained effort controls.
        fields["chat_template_kwargs"] = {"enable_thinking": level != "none"}
    return fields
