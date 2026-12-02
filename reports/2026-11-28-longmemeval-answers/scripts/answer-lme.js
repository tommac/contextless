export const meta = {
  name: 'answer-lme',
  description: 'LongMemEval-S answers: a model answers each question from each kind of packet (question alone, whole history, and the engine with and without the map), for a blind judge to score afterwards',
  phases: [
    { title: 'Answer', detail: 'one call per question and arm' },
  ],
}

// args: { root, ask, arms: [names], questions: [{ qid, message }], answerModel, effort }
const L = args.root
const ASK = args.ask
const ARMS = args.arms

const ANSWER = {
  type: 'object',
  properties: { answer: { type: 'string', description: 'The answer, plain text, at most 150 words' } },
  required: ['answer'],
}

const ONLY = 'Do not open any other file, list any directory, run any command, search the web or use any other tool. The test is void if you look at anything else.'

const HOW = [
  'Answer from the conversation only, never from outside knowledge. If the conversation does not contain what the question needs, say plainly that it was not mentioned; do not guess.',
  'If the message asks for advice or a recommendation, give it, using what the conversation says about the user.',
  'Write the answer itself, plainly, for someone who has not seen the conversation. Do not mention records, files, sessions, turn numbers or paragraph ids.',
  'Return the answer in the answer field as plain text of at most 150 words.',
]

const nonePrompt = q => [
  'You are taking part in a test of how well a question about a long conversation can be answered. You are given only the question, not the conversation.',
  '',
  ONLY,
  '',
  'The question:',
  '',
  q.message,
  '',
  'Answer only if the answer can be known without the conversation. Otherwise say that you do not know.',
  'Return the answer in the answer field as plain text of at most 150 words.',
].join('\n')

const fullPrompt = q => [
  'You are taking part in a test of how well a question about a long conversation can be answered when the whole conversation is in front of you.',
  '',
  'Read exactly one file with the Read tool: ' + L + '/work/full/' + q.qid + '/full.md',
  'The file is very long. Read all of it, in consecutive parts (use offset and limit, and allow_large if a part is refused for size), from the first line to the last, before answering. Do not skip any part and do not search inside it instead of reading it.',
  '',
  ONLY,
  '',
  'The file holds every earlier session between a user and an assistant, word for word with their dates, and at its very end the current date and a question from the user. Answer that question.',
  ...HOW,
].join('\n')

const livePrompt = (q, arm) => [
  'You are taking part in a test of how well a question about a long conversation can be answered from the packet that an assistant\'s memory engine builds for it, and one request for more.',
  '',
  'Step 1. Read exactly this file with the Read tool: ' + L + '/p/' + q.qid + '/' + arm + '.md',
  'If it is too long to read at once, read it in consecutive parts until you have read all of it. It is the packet the engine gives an assistant that has no other memory of the conversation: rules, records of the conversation, and at its end the message to answer, which holds the current date and the question. Ids look like t000012 (a turn) and t000012#a3 (paragraph 3 of that turn).',
  '',
  'The packet\'s rules describe a reply format (a handoff JSON, a status such as needs_recall, a file to write). Do not follow that part: in this test you write no handoff and no file. What the rules call a recall request (recall_ids, recall_queries) you make in step 2, with a command.',
  '',
  'Step 2. You may make one recall request for parts of the conversation to read word for word: ids (paragraphs, runs of paragraphs or whole turns, written as the packet writes them), searches (a few words each: names, numbers, identifiers or a short exact phrase; at most 5), or both. Choose what you need to answer the question fully and correctly, the most important first. What comes back is limited, so ask for what matters and not for everything: if the packet has a map of the conversation, its section says how much one request brings back; if it has none, at most 20 ids are put back. A whole turn costs every paragraph of it, and each search puts back only its few best passages. Make the request by running exactly one command with the Bash tool, once, with your ids and searches in place of the examples, each id in single quotes and each search in single quotes after its own -q:',
  '',
  '  ' + ASK + ' ' + q.qid + ' ' + arm + " 't000012#a3' 't000040#a1-2' -q 'harbour wall tender'",
  '',
  'The command prints the path of a file holding what the request put back: read all of that file with the Read tool. The command works only once for this question. If it reports an error in how you wrote the request, correct it and run it again; otherwise do not run it again. If the packet already holds everything the answer needs, you may skip the request.',
  '',
  'Do not open any other file, list any directory, run any other command, search the web or use any other tool. The test is void if you look at anything else.',
  '',
  'Step 3. Answer the question in the message using only the packet and what your request put back.',
  ...HOW,
].join('\n')

const promptFor = (arm, q) => {
  if (arm === 'none') return nonePrompt(q)
  if (arm === 'full') return fullPrompt(q)
  return livePrompt(q, arm)
}

phase('Answer')
const rows = await pipeline(
  args.questions,
  async (q) => {
    const got = await parallel(ARMS.map(arm => () => {
      const opts = { label: 'answer:' + arm + ':' + q.qid, phase: 'Answer', schema: ANSWER, effort: args.effort || 'medium' }
      if (args.answerModel) opts.model = args.answerModel
      return agent(promptFor(arm, q), opts)
    }))
    const out = { qid: q.qid }
    ARMS.forEach((arm, k) => { out[arm] = got[k] && got[k].answer ? String(got[k].answer).length : 0 })
    return out
  }
)
const done = rows.filter(Boolean)
log(done.length + ' of ' + args.questions.length + ' questions answered')
// the answers themselves are rebuilt from the run's journal (collect.py)
return { answered: done.length, of: args.questions.length, lengths: done.slice(0, 3) }
