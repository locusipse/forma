-- Extract: draws the graph of a project from its code, top down. The atlas comes first (the systems and what each needs),
-- then, of each system the person chooses, its parts and what it can do. Every step is a proposal that stops at a gate;
-- approved, `forma extract-step apply` adds it to the project's graph as a change set and one commit. Nothing reaches the
-- graph before that.
--
-- Input: {"project": "<the project's ID>", "depth": "systems" | "parts" | "features" (the default),
--         "max_cost_usd": 10, "max_read_bytes": 60000}
--
-- This file is written into Forma's home with the paths of the forma program and of the home. The run may execute that
-- program alone; the code is read by it and reaches a model only as data, in a turn with no tool.

local wf = require("centurion.workflow")

local FORMA = "/REPLACE/WITH/FORMA/PROGRAM"
local HOME = "/REPLACE/WITH/FORMA/HOME"
local DRAFT = "forma/extract-draft@1"

local DEFAULT_COST, MOST_COST = 10, 50
local TURN_BUDGET, LEAST_BUDGET = 1, 0.05
local DEFAULT_READ, LEAST_READ, MOST_READ = 60000, 8000, 150000
-- How often a proposal is corrected by the person's words, mended after the program refused it, and drawn again because
-- the code or the graph changed under it.
local MAX_CORRECTIONS, MAX_REPAIRS, MAX_REDRAWS = 3, 1, 2
local MAX_CHOICE_ASKS = 3
local MAX_WORDS_BYTES = 4000

local input = json.decode(workflow.input())
local project = input.project
local depth = input.depth or "features"
local max_cost = input.max_cost_usd or DEFAULT_COST
local max_read = input.max_read_bytes or DEFAULT_READ
if depth ~= "systems" and depth ~= "parts" and depth ~= "features" then
  return wf.fail("bad_input", "depth is systems, parts or features")
elseif type(max_cost) ~= "number" or max_cost < LEAST_BUDGET or max_cost > MOST_COST then
  return wf.fail("bad_input", "max_cost_usd is a number from " .. LEAST_BUDGET .. " to " .. MOST_COST)
elseif math.type(max_read) ~= "integer" or max_read < LEAST_READ or max_read > MOST_READ then
  return wf.fail("bad_input", "max_read_bytes is a whole number from " .. LEAST_READ .. " to " .. MOST_READ)
end

local cost, calls = 0, 0
local added, questions, applied = {}, {}, {}
local rejected, failed, notes = {}, {}, {}
local left_out, seen_left_out = {}, {}
local revisions, code_changes = nil, {}
local stopped = nil

local function next_key(what)
  calls = calls + 1
  return "s" .. calls .. "-" .. what
end

-- One step of forma, which answers JSON. A refusal is an answer.
local function step(argv, stdin)
  local command = { FORMA, "extract-step", argv[1], project, "--home", HOME }
  for at = 2, #argv do
    command[#command + 1] = argv[at]
  end
  local key = next_key(argv[1])
  local ran = json.decode(workflow.activity(key, "centurion.check@1",
    json.encode({ name = key, argv = json.array(command), stdin = stdin })))
  if not ran.passed then
    local said = ran.stderr.text ~= "" and ran.stderr.text or "exit " .. tostring(ran.exit_status)
    return wf.fail("forma_failed", "forma extract-step " .. argv[1] .. " failed: " .. said)
  elseif ran.stdout.truncated then
    return wf.fail("forma_failed", "the answer of forma extract-step " .. argv[1] .. " is too long")
  end
  return json.decode(ran.stdout.text)
end

local function note_left_out(lines)
  for _, line in ipairs(lines or {}) do
    if not seen_left_out[line] then
      seen_left_out[line] = true
      left_out[#left_out + 1] = line
    end
  end
end

-- Remembers where each repository was, and says which moved since the run last looked.
local function note_revisions(now)
  if revisions ~= nil then
    local names = {}
    for name in pairs(now) do
      names[#names + 1] = name
    end
    table.sort(names)
    for _, name in ipairs(names) do
      if revisions[name] ~= now[name] then
        code_changes[#code_changes + 1] = name .. " moved to " .. string.sub(now[name], 1, 12)
      end
    end
  end
  revisions = now
end

-- What there is to read, or nil and why when the graph has changes that a person has yet to commit and the run has
-- something to show already.
local function facts(under_way)
  local found = step({ "facts", "--max-bytes", tostring(max_read), "--max-cost", tostring(max_cost) })
  if found.refused == "uncommitted" then
    if under_way then
      return nil, found.why
    end
    return wf.fail("graph", found.why)
  elseif found.refused then
    return wf.fail(found.refused, found.why)
  end
  note_revisions(found.revisions)
  note_left_out(found.left_out)
  return found
end

local function result(state)
  return workflow.complete(json.encode({
    project = project, state = state, added = json.array(added), questions = json.array(questions),
    applied = json.array(applied), rejected = json.array(rejected), failed = json.array(failed), notes = json.array(notes),
    left_out = json.array(left_out), code_changes = json.array(code_changes), cost_usd = cost, max_cost_usd = max_cost,
  }))
end

-- A turn whose cost is not known is taken to have cost all it was allowed.
local function count_in_full(budget, reported)
  cost = cost + math.max(budget, reported)
  notes[#notes + 1] = string.format("A model turn reported no cost: its whole limit of %.2f USD is counted.", budget)
end

-- One model turn, or nil and why there was none.
local function turn(task, corrections, refused, earlier)
  local budget = math.min(TURN_BUDGET, max_cost - cost)
  if budget < LEAST_BUDGET then
    stopped = "cost"
    return nil, "the run's limit of " .. max_cost .. " USD leaves no turn"
  end
  local group = next_key("draft")
  workflow.children(group, {
    workflow = DRAFT,
    items = { { key = "turn", input = json.encode({
      task = task, corrections = json.array(corrections), refused = refused, earlier = earlier, budget_usd = budget,
    }) } },
    concurrency = 1,
    on_failure = "collect_all",
    grants = { "turn.call" },
  })
  local status, body = workflow.child_result(group, "turn")
  if status ~= "completed" then
    count_in_full(budget, 0)
    return nil, "the model turn ended " .. status
  end
  local done = json.decode(body)
  if done.cost_unknown then
    count_in_full(budget, done.cost_usd)
  else
    cost = cost + done.cost_usd
  end
  if done.outcome == "invalid_output" then
    return done
  elseif done.outcome ~= "completed" then
    return nil, "the model turn did not complete: " .. done.outcome
  end
  return done
end

local function cut(words)
  if #words <= MAX_WORDS_BYTES then
    return words
  end
  local at = MAX_WORDS_BYTES
  while at > 0 and string.byte(words, at + 1) >= 128 and string.byte(words, at + 1) < 192 do
    at = at - 1
  end
  return string.sub(words, 1, at)
end

local gates = {}
local function gate_name(kind)
  gates[kind] = (gates[kind] or 0) + 1
  return kind .. "-" .. gates[kind]
end

-- Draws one step: of the project for the atlas, else of the system given.
local function draw(name, system)
  local what = name == "atlas" and "the atlas" or name .. " of " .. system.name
  wf.phase(name == "atlas" and "Atlas" or (name == "parts" and "Parts of " or "Features of ") .. system.name)
  local function fail_step(why)
    failed[#failed + 1] = { step = what, why = why }
  end
  local scope = { "--step", name, "--max-bytes", tostring(max_read) }
  if system ~= nil then
    scope[#scope + 1] = "--system"
    scope[#scope + 1] = system.id
  end
  local corrections, refused, earlier, repairs, redraws = {}, "", "", 0, 0
  while true do
    local given = step({ "task", table.unpack(scope) })
    if given.refused == "too-large" or given.refused == "not-read" or given.refused == "uncommitted" then
      return fail_step(given.why)
    elseif given.refused then
      return wf.fail(given.refused, given.why)
    end
    note_revisions(given.revisions)
    note_left_out(given.left_out)
    local done, why = turn(given.task, corrections, refused, earlier)
    if done == nil then
      return fail_step(why)
    end
    local drawn = done.outcome == "completed"
      and json.encode({ graph = given.graph, revisions = given.revisions, reply = done.reply })
    local plan = drawn and step({ "check", table.unpack(scope) }, drawn)
      or { refused = "reply", why = "it was not the JSON object the task asks for" }
    if plan.refused == "reply" then
      if repairs == MAX_REPAIRS then
        return fail_step("two replies could not be used; the last: " .. plan.why)
      end
      repairs = repairs + 1
      refused, earlier = cut(plan.why), drawn and json.encode(done.reply) or ""
    elseif plan.refused == "code-changed" or plan.refused == "graph-changed" then
      if redraws == MAX_REDRAWS then
        return fail_step(plan.why)
      end
      redraws = redraws + 1
    elseif plan.refused then
      return wf.fail(plan.refused, plan.why)
    elseif #plan.added == 0 and #plan.questions == 0 then
      for _, note in ipairs(plan.notes) do
        notes[#notes + 1] = note
      end
      return
    else
      local left = MAX_CORRECTIONS - #corrections
      local summary = plan.summary .. "\n" .. (left > 0
        and "To correct it, reject and give what is wrong as the reason: it is proposed again (" .. left .. " more)."
          .. " To leave all of it out, reject with the one word drop."
        or "Reject to leave all of it out. It was corrected " .. MAX_CORRECTIONS .. " times and is not proposed again.")
      if #given.left_out > 0 then
        local shown = {}
        for at = 1, math.min(#given.left_out, 6) do
          shown[at] = given.left_out[at]
        end
        summary = summary .. "\nThe model did not read all of the code: " .. table.concat(shown, "; ")
          .. (#given.left_out > 6 and "; and " .. #given.left_out - 6 .. " more" or "") .. "."
      end
      if #code_changes > 0 then
        summary = summary .. "\nThe code changed during this run: " .. code_changes[#code_changes] .. "."
      end
      local approved, answer = wf.gate(gate_name(name), summary)
      if approved then
        local made = step({ "apply", table.unpack(scope) }, drawn)
        if made.refused == "code-changed" or made.refused == "graph-changed" then
          if redraws == MAX_REDRAWS then
            return fail_step(made.why)
          end
          redraws = redraws + 1
          notes[#notes + 1] = "An approved proposal of " .. what .. " was not added, and was drawn again: " .. made.why
        elseif made.refused == "uncommitted" then
          return fail_step("the proposal you approved was not added: " .. made.why)
        elseif made.refused then
          return wf.fail(made.refused, made.why)
        else
          applied[#applied + 1] = made.applied
          for _, each in ipairs(made.added) do
            added[#added + 1] = each
          end
          for _, each in ipairs(made.questions) do
            questions[#questions + 1] = each
          end
          for _, note in ipairs(made.notes) do
            notes[#notes + 1] = note
          end
          return
        end
      elseif left > 0 and answer.reason ~= nil and answer.reason ~= "" and string.lower(answer.reason) ~= "drop" then
        corrections[#corrections + 1] = cut(answer.reason)
        refused, earlier = "", json.encode(done.reply)
        repairs = 0
      else
        rejected[#rejected + 1] = what
        return
      end
    end
  end
end

local start = facts()
if start.too_large then
  return wf.fail("too_large", start.too_large)
end
local approved = wf.gate("start-1", start.summary)
if not approved then
  return result("not_started")
end

draw("atlas", nil)

if depth ~= "systems" and stopped == nil then
  local now, why_not = facts(true)
  if now == nil and #failed == 0 then
    failed[1] = { step = "the systems' parts", why = why_not }
  end
  local systems = now and now.systems or {}
  local chosen = nil
  local ask = "Which systems should be drawn further? Name them with commas between, or answer all or none."
  for _, each in ipairs(systems) do
    ask = ask .. "\n- " .. each.name .. (each.code and "" or " (the graph does not say which code it is)")
      .. (each.parts + each.features > 0
      and " (has " .. each.parts .. " parts and " .. each.features .. " features)" or "")
  end
  local complaint = ""
  for _ = 1, #systems > 0 and MAX_CHOICE_ASKS or 0 do
    local words = wf.ask(gate_name("choose"), string.sub(complaint .. ask, 1, 16000))
    local said = step({ "select" }, words or "")
    if #said.unknown == 0 then
      chosen = said.systems
      break
    end
    complaint = "No system is named " .. table.concat(said.unknown, ", ") .. ".\n"
  end
  if chosen == nil and #systems > 0 then
    notes[#notes + 1] = "No system was chosen: none was named as they are listed."
  end
  for _, system in ipairs(chosen or {}) do
    if stopped ~= nil then
      break
    end
    draw("parts", system)
    if depth == "features" and stopped == nil then
      draw("features", system)
    end
  end
end

-- A run that drew nothing because no turn could be used has failed.
if #applied == 0 and #rejected == 0 and #failed > 0 and stopped == nil then
  return wf.fail("nothing_drawn", "nothing could be drawn: " .. failed[1].step .. ": " .. failed[1].why)
end
return result(stopped == "cost" and "stopped_at_cost" or "done")
