-- Drafts a change set from one drop, by driving the plugin's author and steer skills for one model turn.
-- Input: what `forma intake` gives of the drop (its "drop", "nodes" and "sent_back"), "answers" to questions asked
-- before, and, when the program refused an earlier reply, why ("refused") and that reply ("earlier"), or "" for both;
-- "budget_usd", what the turns may cost together; and the plugin's files as `forma skill show --json` gives them: the
-- steer skill ("skill"), the files it refers to ("references") and the text of its questions.json ("questions").
-- Result: {"asks", "name", "text", "undo", "edits", "statements", "skill_sha256", "cost_usd", "unknown_usd"}: questions for
-- the author, or edits as `forma propose --edits` reads them. "unknown_usd" is the part of "cost_usd" that no turn reported
-- and that is counted for the limit. A failure says both, and as "turn" how the last turn ended.
--
-- This checks what can be told from the reply alone. The program checks the rest: it makes the edits in a copy of the
-- graph, lints it and looks for the words of each statement in the drop.

local wf = require("centurion.workflow")

-- Steer says what the task is, and is the turn's system text. Author says how a new system is written and the format how
-- a manifest is; they go in the message, because a system text holds 16 KiB.
local FILES = {
  "plugins/forma/skills/author/SKILL.md",
  "plugins/forma/references/graph-format.md",
}
local MAX_ASKS = 4
local MAX_ASK_BYTES = 2000
local MAX_TEXT_BYTES = 2000

local input = json.decode(workflow.input())
local last_line = #input.drop.lines

local steer = input.skill
local references, sums = {}, { steer.sha256 }
for at, path in ipairs(FILES) do
  local file = input.references[at]
  references[at] = { type = "text", text = "The file " .. path .. ", which the skill refers to:\n\n" .. file.content }
  sums[at + 1] = file.sha256
end
local may_ask, ask_ids = {}, {}
for _, each in ipairs(json.decode(input.questions).questions) do
  if each.gate == "question" then
    may_ask[each.id] = true
    ask_ids[#ask_ids + 1] = each.id
  end
end

local function list(value)
  return json.array(value or {})
end

local task = {
  task = "intake",
  drop = { name = input.drop.name, lines = list(input.drop.lines) },
  nodes = list(input.nodes),
  sent_back = list(input.sent_back),
  answers = list(input.answers),
}
if input.refused ~= "" then
  task.refused, task.earlier = input.refused, input.earlier
end
task = json.encode(task)

local text, whole = { type = "string" }, { type = "integer" }
local function object(required, properties)
  return { type = "object", required = json.array(required), additionalProperties = false, properties = properties }
end
local schema = object({ "asks", "name", "text", "undo", "edits", "statements" }, {
  asks = {
    type = "array",
    items = object({ "id", "question", "first", "last" }, {
      id = { type = "string", enum = json.array(ask_ids) }, question = text, first = whole, last = whole,
    }),
  },
  name = text,
  text = text,
  undo = { type = "string", enum = json.array({ "cheap", "costly", "one-way" }) },
  edits = {
    type = "array",
    items = object({ "op", "node" }, {
      op = { type = "string", enum = json.array({ "add", "change", "remove" }) }, node = text, manifest = text, text = text,
    }),
  },
  statements = {
    type = "array",
    items = object({ "node", "part", "first", "last", "words" }, {
      node = text, part = text, first = whole, last = whole, words = text,
    }),
  },
})

local function bad_lines(each)
  return each.first < 1 or each.last < each.first or each.last > last_line
end

-- What is wrong with a reply, or nil.
local function wrong(reply)
  if #reply.asks > 0 then
    if #reply.edits > 0 or #reply.statements > 0 then
      return "it asks and edits: leave the edits and the statements empty until the questions are answered"
    elseif #reply.asks > MAX_ASKS then
      return "it asks " .. #reply.asks .. " questions, and " .. MAX_ASKS .. " is the most"
    end
    for at, ask in ipairs(reply.asks) do
      if not may_ask[ask.id] then
        return "question " .. at .. " is " .. ask.id .. ", which the skill does not declare as a question"
      elseif ask.question == "" or #ask.question > MAX_ASK_BYTES then
        return "question " .. at .. " is empty or longer than " .. MAX_ASK_BYTES .. " bytes"
      elseif bad_lines(ask) then
        return "question " .. at .. " is about lines the drop does not have: it has 1 to " .. last_line
      end
    end
    return nil
  end
  if #reply.edits == 0 then
    -- A drop that has nothing for the graph is an answer. A statement about nothing is not.
    return #reply.statements > 0 and "it states parts and has no edits" or nil
  elseif reply.name == "" or reply.text == "" or #reply.text > MAX_TEXT_BYTES then
    return "the change has no name, or its text is empty or longer than " .. MAX_TEXT_BYTES .. " bytes"
  end
  local edited = {}
  for at, edit in ipairs(reply.edits) do
    if edited[edit.node] then
      return edit.node .. " has two edits: give one for each node"
    elseif edit.op == "add" and (edit.manifest == nil or edit.manifest == "") then
      return "edit " .. at .. " adds " .. edit.node .. " with no manifest"
    end
    edited[edit.node] = true
  end
  for at, each in ipairs(reply.statements) do
    if not edited[each.node] then
      return "statement " .. at .. " is about " .. each.node .. ", which no edit is of"
    elseif bad_lines(each) then
      return "statement " .. at .. " names lines the drop does not have: it has 1 to " .. last_line
    end
  end
end

local cost, unknown = 0, 0
-- How the last turn ended.
local last = nil
problem = nil

-- A failure says what the turns before it cost.
local function give_up(code, message)
  return workflow.fail(json.encode({ code = code, message = message, cost_usd = cost, unknown_usd = unknown, turn = last }))
end

for _ = 1, 2 do
  -- Each turn may cost 2 USD, and no more than what the run still has.
  local budget = math.min(2, input.budget_usd - cost)
  if budget < 0.05 then
    break
  end
  local content = {}
  for at, reference in ipairs(references) do
    content[at] = reference
  end
  content[#content + 1] = { type = "text", text = problem == nil and "Do the task below."
    or "Do the task below. An earlier reply could not be used: " .. problem .. "." }
  content[#content + 1] = { type = "text", text = task }
  local reply = wf.model({
    vendor = "claude",
    model = "sonnet",
    effort = "medium",
    system = steer.content,
    messages = { { role = "user", content = content } },
    response_schema = schema,
    max_budget_usd = budget,
    deadline_ms = 600000,
  })
  for _, call in ipairs(reply.model_calls or {}) do
    -- A turn whose cost is not known is taken to have cost all it was allowed.
    if type(call.cost_usd) == "number" then
      cost = cost + call.cost_usd
    else
      cost, unknown = cost + budget, unknown + budget
    end
  end
  last = { outcome = reply.outcome, reason = reply.reason }
  if reply.outcome == "completed" then
    local said = reply.structured
    problem = wrong(said)
    if problem == nil then
      return workflow.complete(json.encode({
        asks = list(said.asks),
        name = said.name,
        text = said.text,
        undo = said.undo,
        edits = list(said.edits),
        statements = list(said.statements),
        skill_sha256 = json.array(sums),
        cost_usd = cost,
        unknown_usd = unknown,
      }))
    end
  elseif reply.outcome == "invalid_output" then
    problem = "it was not the JSON object the task asks for"
  else
    return give_up("turn_" .. reply.outcome, "the model turn did not complete: " .. reply.outcome)
  end
end
if last ~= nil and last.outcome == "invalid_output" then
  -- No reply that could be read came of it: the turn did not get as far as being wrong.
  return give_up("invalid_draft", "two turns gave nothing usable; the last: invalid_output"
    .. (last.reason and " (" .. last.reason .. ")" or ""))
end
return give_up("invalid_draft", "two replies could not be used; the last: " .. problem)
