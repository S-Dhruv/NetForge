# NetForge — OCR Evaluation Direction

Source of truth: `docs/SPECIFICATION.md` and M4 in `docs/milestones.md`.

## M4 evaluation boundary

The first benchmark uses one plain-text image with manually verified reference text and two OCR engines. It reports raw outputs, character error rate (CER), word error rate (WER), and inference latency for each engine. Keep evaluation deterministic and reproducible from the stored output and reference.

Treat this as a workflow check and a comparison on that input, not evidence that one engine is broadly superior. Preserve each engine result independently. Report inference failure separately from evaluation failure.

## Deferred

No universal aggregate score is defined. LLM-based judging, consensus references, tables/structured extraction, broad datasets, category leaderboards, cost comparisons, and generalized rankings remain deferred until their evaluation data and requirements are agreed. Do not infer a model choice from this document.
