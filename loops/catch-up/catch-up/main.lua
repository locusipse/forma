-- Brings a pinned project forward. It reports which versions change what the
-- project uses, has a model draft fixes only when some change reaches it, and
-- a person approves the fixes and the moved links together. Nothing changes
-- before that.
-- Input: {"project": ID, "max_cost_usd": n, "env": {...}}.
-- Every read, check and write is a step of the forma program, which the input
-- names along with a folder it runs in and the person's git settings.
local wf = require("centurion.workflow")

local TURNS, TURN_USD, LEAST_USD = 3, 1.0, 0.05

local HOME = "/REPLACE/WITH/FORMA/HOME"
local input = json.decode(workflow.input())
local spent = 0
-- The part of "spent" that no turn reported, and how the last turn that gave nothing ended.
local unknown, model_failed = 0, nil

-- What a child's run that did not complete says of its turn: why it gave nothing. Its cost is counted here; one that says
-- none is taken to have cost all it was allowed.
local function turn_lost(body, budget)
  local why = tostring(body)
  local failure = string.sub(why, 1, 1) == "{" and json.decode(why) or {}
  if type(failure.cost_usd) == "number" then
    spent, unknown = spent + failure.cost_usd, unknown + (failure.unknown_usd or 0)
  else
    spent, unknown = spent + budget, unknown + budget
  end
  model_failed = failure.turn or { outcome = "lost" }
  return failure.message or why
end

-- Runs one step of forma, or returns nil and why it did not run.
local function step(key, name, value)
  local ran = json.decode(workflow.activity(key, "centurion.check@1", json.encode({
    name = key, argv = json.array({ input.forma, "work-step", name, "--home", HOME, "--git", input.git }), stdin = json.encode(value), env = input.env,
  })))
  if not ran.passed or ran.stdout.truncated then
    return nil, ran.stderr.text ~= "" and ran.stderr.text or "the step " .. name .. " did not finish"
  end
  return json.decode(ran.stdout.text)
end

local function finish(text)
  return wf.finish({ summary = text, cost_usd = spent, unknown_usd = unknown, model_failed = model_failed })
end

local read, problem = step("read", "catch-up-read", { project = input.project })
if read == nil then
  return wf.fail("unreadable", problem)
end
if #read.links == 0 then
  if read.stuck > 0 then
    return finish("Nothing can be brought forward in " .. read.label .. " now. Nothing was changed.")
  end
  return finish(read.label .. " is up to date. Nothing was changed.")
end
local touched = #read.nodes > 0

local feedback, outcome = {}, nil
for turn = 1, touched and TURNS or 1 do
  local made = { edits = json.array({}), why = "" }
  if touched then
    local budget = math.min(TURN_USD, input.max_cost_usd - spent)
    if budget < LEAST_USD then
      outcome = "the cost limit was reached"
      break
    end
    local key = "draft-" .. turn
    local links = {}
    for _, link in ipairs(read.links) do
      if link.touched then
        links[#links + 1] = link
      end
    end
    workflow.children(key, {
      workflow = "forma/catch-up-draft@1",
      items = { { key = "draft", input = json.encode({
        links = json.array(links), nodes = json.array(read.nodes), feedback = json.array(feedback), max_budget_usd = budget,
      }) } },
      concurrency = 1,
      on_failure = "collect_all",
      grants = { "turn.call" },
    })
    local status, body = workflow.child_result(key, "draft")
    if status ~= "completed" then
      outcome = "no draft: " .. turn_lost(body, budget)
      break
    end
    made = json.decode(body)
    spent, unknown = spent + made.cost_usd, unknown + (made.unknown_usd or 0)
  end
  local draft = { project = read.project.id, digest = read.digest, edits = json.array(made.edits), why = made.why }
  local checked, unchecked = step("check-" .. turn, "catch-up-check", draft)
  if checked == nil then
    outcome = unchecked
    break
  elseif checked.stale then
    outcome = checked.refused
    break
  elseif not checked.ok then
    outcome = "the draft could not be used: " .. checked.refused
    feedback[#feedback + 1] = { edits = json.array(made.edits), reason = checked.refused }
  else
    local approved, answer = wf.gate("catch-up-" .. turn, checked.summary)
    if approved then
      local applied, failed = step("apply", "catch-up-apply", draft)
      if applied == nil then
        return wf.fail("cut_short", "The change to " .. read.label .. " was cut short (" .. failed ..
          "). Run 'forma catch-up' for that project again: it puts back what is half made.")
      end
      local before = applied.note ~= "" and ". Before that, " .. applied.note or ""
      if not applied.applied then
        outcome = applied.why .. before
      else
        local moved = #read.links == 1 and "1 link moved" or #read.links .. " links moved"
        local fixed = #made.edits > 0 and ", with the fixes" or ""
        return finish(read.label .. " was brought forward: " .. moved .. fixed .. before .. ".")
      end
      break
    end
    outcome = "rejected"
    if not touched or answer.reason == nil or answer.reason == "" then
      break
    end
    feedback[#feedback + 1] = { edits = json.array(made.edits), reason = answer.reason }
  end
end
return finish("Nothing was changed in " .. read.label .. ": " .. tostring(outcome) .. ".")
