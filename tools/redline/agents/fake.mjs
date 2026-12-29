/** Answers without a model, for tests and for trying the page. A question that is JSON is given back as the agent's output. */
export function createAgent() {
  return {
    async ask({ prompt }, signal) {
      const { question, document } = JSON.parse(prompt);
      if (question === 'wait') await new Promise((_, failed) => signal.addEventListener('abort', () => failed(signal.reason), { once: true }));
      try { return JSON.parse(question); } catch { /* an ordinary question */ }
      const first = document.find(b => b.kind === 'text' && b.text !== null);
      if (!first || !/change|shorter|edit/i.test(question)) return { answer: `The report has ${document.length} blocks. (This is the stand-in agent.)`, edits: [] };
      return { answer: 'Here is a shorter version. (This is the stand-in agent.)', edits: [{ block: first.id, action: 'change', text: `${first.text.split(/\s+/).slice(0, 6).join(' ')}.` }] };
    },
  };
}
