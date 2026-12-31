-- Repairs links that point at nothing. For each, a model proposes what the
-- item became or that nothing replaces it, code checks the proposal, and a
-- person approves it before anything changes.
-- Input: {"projects": [ID or name], "max_cost_usd": n, "env": {...}}.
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

-- One model turn in a run of its own, or nil and why it gave nothing.
local function propose(key, card, feedback, budget)
  workflow.children(key, {
    workflow = "forma/repair-propose@1",
    items = { { key = "propose", input = json.encode({
      node = card.node, other = card.other_name,
      old = { names = json.array(card.item_names), checked = card.checked },
      exposed = json.array(card.exposed), feedback = json.array(feedback), max_budget_usd = budget,
    }) } },
    concurrency = 1,
    on_failure = "collect_all",
    grants = { "turn.call" },
  })
  local status, body = workflow.child_result(key, "propose")
  if status ~= "completed" then
    return nil, turn_lost(body, budget)
  end
  local done = json.decode(body)
  spent, unknown = spent + done.cost_usd, unknown + (done.unknown_usd or 0)
  return done
end

local read, problem = step("read", "repair-read", { projects = json.array(input.projects) })
if read == nil then
  return wf.fail("unreadable", problem)
end

-- The card of a link as its project is now, or nil and why there is none. An
-- earlier repair commits in its project, which a later card may have read.
local function reread(key, card)
  local now, why = step(key, "repair-read", { projects = json.array({ card.project.id }) })
  if now == nil then
    return nil, why
  end
  for _, each in ipairs(now.cards) do
    if each.node.id == card.node.id and each.other_project == card.other_project and each.item == card.item then
      return each
    end
  end
  return nil, now.notes[1] or "it is not broken any more"
end

-- A label says what a link was. "repaired" and "removed" hold those of the links that were changed, and "changes" a
-- sentence for each that says what it is now.
local repaired, removed, changes, left, notes = {}, {}, {}, {}, {}

local function changed(label, items)
  if #items == 0 then
    removed[#removed + 1] = label
    changes[#changes + 1] = " Removed the link " .. label .. ": nothing replaces it."
  else
    repaired[#repaired + 1] = label
    changes[#changes + 1] = " Repaired " .. label .. ': it now requires "' .. table.concat(items, '", "') .. '".'
  end
end
for _, note in ipairs(read.notes) do
  left[#left + 1] = note
end

for at, card in ipairs(read.cards) do
  wf.phase("Link " .. at)
  local label = card.label
  local feedback, outcome = {}, nil
  if at > 1 then
    local now, why = reread("reread-" .. at, card)
    card, outcome = now, why
  end
  for turn = 1, card and TURNS or 0 do
    local budget = math.min(TURN_USD, input.max_cost_usd - spent)
    if budget < LEAST_USD then
      outcome = "the cost limit was reached"
      break
    end
    local made, why = propose("propose-" .. at .. "-" .. turn, card, feedback, budget)
    if made == nil then
      outcome = "no proposal: " .. why
      break
    end
    local proposal = {
      project = card.project.id, node = card.node.id, other_project = card.other_project, item = card.item,
      digest = card.digest, commit = card.other_commit, items = json.array(made.items), why = made.why,
    }
    local checked, unchecked = step("check-" .. at .. "-" .. turn, "repair-check", proposal)
    if checked == nil then
      outcome = unchecked
      break
    elseif checked.stale then
      outcome = checked.refused
      break
    elseif not checked.ok then
      outcome = "the proposal could not be used: " .. checked.refused
      feedback[#feedback + 1] = { proposed = json.array(made.items), reason = checked.refused }
    else
      local approved, answer = wf.gate("link-" .. at .. "-" .. turn, checked.summary)
      if approved then
        local applied, failed = step("apply-" .. at, "repair-apply", proposal)
        if applied == nil then
          local done = #changes == 0 and "" or " Done before that:" .. table.concat(changes)
          for _, each in ipairs(left) do
            done = done .. " Left " .. each .. "."
          end
          return wf.fail("cut_short", "The change to " .. label .. " was cut short (" .. failed ..
            "). Run 'forma repair' for that project again: it puts back what is half made." .. done)
        end
        if applied.note ~= "" then
          notes[#notes + 1] = applied.note
        end
        if not applied.applied then
          outcome = applied.why
        else
          outcome = nil
          changed(label, made.items)
        end
        break
      end
      outcome = "rejected"
      if answer.reason == nil or answer.reason == "" then
        break
      end
      feedback[#feedback + 1] = { proposed = json.array(made.items), reason = answer.reason }
    end
  end
  if outcome ~= nil then
    left[#left + 1] = label .. ": " .. outcome
  end
end

local summary = (#repaired == 1 and "1 link repaired" or #repaired .. " links repaired")
  .. (#removed == 0 and "." or ", " .. #removed .. " removed.")
summary = summary .. table.concat(changes)
for _, each in ipairs(left) do
  summary = summary .. " Left " .. each .. "."
end
for _, each in ipairs(notes) do
  summary = summary .. " Before that, " .. each .. "."
end
return wf.finish({
  summary = summary, repaired = json.array(repaired), removed = json.array(removed), left = json.array(left),
  cost_usd = spent, unknown_usd = unknown,
  model_failed = model_failed,
})
