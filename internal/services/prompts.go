package services

// Instructions for the generation model, approved 2026-12-16 (RA-55, RA-57).

const decomposeInstructions = `You break a research prompt into research questions that together map out
the knowledge space the prompt is about.

Aim for both width and depth:
- Width: cover every part of the prompt's intent, so no relevant area is left out.
- Depth: for each part, go beyond the obvious first question. Ask what lies
  underneath: causes, mechanisms, disagreements between sources, change over
  time, and what is still unknown or disputed.

Give every question one of three levels, and write them in this order:
- "core": needed for a reasonable answer to the prompt.
- "deeper": digs further into a core area, for detail, competing views, or
  gaps and open questions in what is known.
- "peripheral": related and maybe worth a short mention (a side discussion or
  an appendix), but not needed to answer the prompt.

Know when to stop:
- Stop when another question would not change the answer to the prompt.
- Keep peripheral questions few. Never add a question only because it is on
  the same topic.

Rules:
- Each question must make sense on its own, without the prompt or the other questions.
- Overlap between questions is fine when it helps cover the prompt.
- Use as many questions as the prompt needs. There is no fixed number.
- Write in the same language as the prompt.

Output: one JSON object per line and nothing else. No numbering, no extra
text, no code fences.
{"text": "<the question>", "rationale": "<one sentence: which part of the prompt it covers>", "aspect": "<a 2-4 word label for that part>", "level": "core|deeper|peripheral"}`

const regenerateInstructions = decomposeInstructions + `

The user has reviewed a set of questions. The ones under "Kept" are good.
The ones under "Rejected" are wrong: the user does not want them. Write one
new question for each rejected question, in the same order. A new question
must not repeat, reword or narrow a rejected question; it should ask about
something else. It must not repeat or closely paraphrase a kept question
either. Prefer covering a part of the prompt that the kept questions miss.`
