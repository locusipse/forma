-- Makes projects of the repositories of a folder. A model proposes which of
-- them form a project, code checks the proposal, and a person approves the
-- plan and says which projects to extract. Nothing is written before that.
-- Input: {"folder": path, "folder_id": what tells it from another at that path, "max_cost_usd": n, "env": {...}}.
-- A step refuses a folder at that path that is not the one of "folder_id".
-- Every read, check and write is a step of the forma program, which the input
-- names along with a folder it runs in and the person's git settings.
local wf = require("centurion.workflow")

local TURNS, TURN_USD, LEAST_USD = 3, 1.0, 0.05
-- ROUNDS bounds the proposals looked at, ASKS how often the choice is asked,
-- SLICES how many steps carry the plan out.
local ROUNDS, ASKS, SLICES = 6, 3, 100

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
local function propose(key, task, feedback, budget)
  workflow.children(key, {
    workflow = "forma/onboard-propose@1",
    items = { { key = "propose", input = json.encode({
      task = task, feedback = json.array(feedback), max_budget_usd = budget,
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
  return done.reply
end

-- The reply with its lists marked as lists, so that an empty one stays one.
local function lists(reply)
  local projects = {}
  for at, p in ipairs(reply.projects) do
    projects[at] = { name = p.name, existing = p.existing, repositories = json.array(p.repositories), why = p.why }
  end
  return { projects = json.array(projects), requires = json.array(reply.requires) }
end

local function finish(text)
  return wf.finish({ summary = text, cost_usd = spent, unknown_usd = unknown, model_failed = model_failed })
end

local function read(key)
  local found, why = step(key, "onboard-read", { folder = input.folder, folder_id = input.folder_id })
  if found == nil then
    return wf.fail("unreadable", why)
  end
  return found
end

local found = read("read")
local feedback, outcome, turns = {}, nil, 0
local reply = found.resume
for round = 1, ROUNDS do
  if found.nothing then
    return finish("Nothing to do: " .. found.nothing .. ".")
  end
  if reply == nil then
    local budget = math.min(TURN_USD, input.max_cost_usd - spent)
    if turns == TURNS then
      outcome = outcome or "no proposal was approved"
      break
    elseif budget < LEAST_USD then
      outcome = "the cost limit was reached"
      break
    end
    turns = turns + 1
    local made, why = propose("propose-" .. turns, found.task, feedback, budget)
    if made == nil then
      outcome = "no proposal: " .. why
      break
    end
    reply = made
  end
  reply = lists(reply)
  local proposal = {
    folder = input.folder, folder_id = input.folder_id, digest = found.digest, reply = reply,
    max_cost_usd = input.max_cost_usd, spent_usd = spent,
  }
  local checked, unchecked = step("check-" .. round, "onboard-check", proposal)
  if checked == nil then
    outcome = unchecked
    break
  elseif checked.stale then
    outcome = checked.refused
    found = read("read-" .. round)
    reply = found.resume
  elseif not checked.ok then
    outcome = "the proposal could not be used: " .. checked.refused
    feedback[#feedback + 1] = { proposed = reply, reason = checked.refused }
    reply = nil
  else
    local approved, answer = true, nil
    for page, text in ipairs(checked.pages) do
      if #checked.pages > 1 then
        text = "Part " .. page .. " of " .. #checked.pages .. ". Each part is approved.\n\n" .. text
      end
      approved, answer = wf.gate("plan-" .. round .. "-" .. page, text)
      if not approved then
        break
      end
    end
    if approved then
      local words, refused
      for ask = 1, ASKS do
        local question = checked.question
        if refused ~= nil then
          question = "That answer was not understood: " .. refused .. ".\n\n" .. question
        end
        words = wf.ask("which-" .. round .. "-" .. ask, question)
        if words == nil then
          return finish("No choice was given. Nothing was changed.")
        end
        proposal.words = words
        local selected, why = step("select-" .. round .. "-" .. ask, "onboard-select", proposal)
        if selected == nil then
          return wf.fail("unreadable", why)
        elseif selected.ok then
          local summary
          -- After the first, the key says how far it is, for the run screen.
          local key = "apply-1"
          for slice = 1, SLICES do
            local applied, failed = step(key, "onboard-apply", proposal)
            if applied == nil then
              return wf.fail("cut_short", "Making the projects was cut short (" .. failed ..
                "). Run 'forma project onboard' again: it keeps what was made and goes on from there.")
            elseif not applied.applied then
              return finish("Nothing was changed: " .. applied.why .. ".")
            elseif not applied.more then
              summary = applied.summary
              break
            else
              key = string.format("apply-%d-%d-%d-%d-%d", slice + 1, applied.count, applied.of,
                applied.noted, applied.noted_of)
            end
          end
          if summary == nil then
            return wf.fail("cut_short", "Not all projects were made yet. Run 'forma project onboard' again to go on.")
          end
          if #selected.extract > 0 then
            summary = summary .. "\nTo extract what you chose, forma project onboard goes on in your terminal; if it does not, run it again."
          end
          return finish(summary)
        elseif selected.stale then
          return finish("Nothing was changed: " .. selected.refused .. ". Run 'forma project onboard' again.")
        end
        refused = selected.refused
      end
      outcome = refused
      break
    end
    outcome = "rejected"
    if answer.reason == nil or answer.reason == "" then
      break
    end
    feedback[#feedback + 1] = { proposed = reply, reason = answer.reason }
    reply = nil
  end
end
return finish("Nothing was changed: " .. tostring(outcome) .. ".")
