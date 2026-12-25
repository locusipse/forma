-- Builds one unit of a graph: a builder writes its files in a worktree of forma's, the evals run on what it wrote, and a
-- unit that passes is one commit on the build branch. What failed goes back to the builder, a few times at most.
--
-- Input: {"project", "unit", "graph": the graph hash of the plan, "branch": the build branch, "base": the commit it
--         starts from, "budget_usd": the most the unit's turns may cost}
-- Result: {"state": "built" | "failed" | "cost" | "stop", "why", "commit", "results": what did not pass, "cost_usd",
--          "notes"}. "stop" ends the whole build: the graph or the repository changed under it.
--
-- This file is written into Forma's home with the paths of the forma program and of the home, the steps shared by the
-- folder's workflows, and the model turn of loops/build/turn/turn.lua. The run may execute the forma program alone.

local wf = require("centurion.workflow")

local FORMA = "/REPLACE/WITH/FORMA/PROGRAM"
local HOME = "/REPLACE/WITH/FORMA/HOME"

--[[common]]

--[[turn]]

local ATTEMPTS, BUILD_TURNS, JUDGE_TURNS = 3, 6, 4
local TURN_BUDGET, LEAST_BUDGET = 1, 0.05
-- The commands of a unit's evals run one after another, each with a limit of its own.
local CHECK_MS = 3600000

local input = json.decode(workflow.input())
local project, unit = input.project, input.unit
local at = { "--unit", unit, "--graph", input.graph, "--branch", input.branch }

local cost, notes = 0, {}
local results = {}

local function step(what, stdin, more, deadline)
  local argv = { what, table.unpack(at) }
  for _, each in ipairs(more or {}) do
    argv[#argv + 1] = each
  end
  return forma_step("build-step", project, argv, stdin, deadline, true)
end

-- How the unit's run ends. workflow.complete returns, so what ends it is handed back to the main chunk.
local function ended(state, why, commit)
  return { state = state, why = why, commit = commit }
end

-- A refusal that nothing done to this unit would mend.
local STOPS = { graph = true, plan = true, ["graph-changed"] = true, dirty = true, branch = true, repositories = true }

-- How a refusal ends the run, or nil for an answer that is none.
local function refusal(answer)
  if answer.refused then
    return ended(STOPS[answer.refused] and "stop" or "failed", answer.why)
  end
end

local function no_money()
  return ended("cost", "the build's cost limit leaves no turn")
end

local function add(open, names)
  local have = {}
  for _, name in ipairs(open) do
    have[name] = true
  end
  for _, name in ipairs(names) do
    if not have[name] then
      open[#open + 1] = name
    end
  end
end

-- One turn of the builder or the judge. Or nil and why there was none, or nil, nil and how the run ends. A turn whose
-- cost is not known is taken to have cost all it was allowed. The names of the files the turn was given are added to seen.
local function turn(role, open, failures, seen)
  local budget = math.min(TURN_BUDGET, input.budget_usd - cost)
  if budget < LEAST_BUDGET then
    return nil, nil, no_money()
  end
  local given = step("look", json.encode({ open = json.array(open), failures = failures }), role == "judge" and { "--judge" } or {})
  if given.refused then
    return nil, nil, refusal(given)
  end
  if seen then
    add(seen, given.given)
  end
  local done = model_turn(role, given.task, budget)
  if done.cost_unknown then
    cost = cost + math.max(budget, done.cost_usd)
    notes[#notes + 1] = string.format("A model turn of %s reported no cost: its whole limit of %.2f USD is counted.", unit, budget)
  else
    cost = cost + done.cost_usd
  end
  if done.outcome ~= "completed" then
    return nil, "the model turn did not complete: " .. done.outcome
  end
  return done.reply
end

-- What the builder could not write and has not been told of in a turn.
local refused = ""

-- The builder's turns of one attempt: true, or nil and why, or nil, nil and how the run ends.
local function write(failures)
  local open = {}
  for _ = 1, BUILD_TURNS do
    local reply, why, last = turn("build", open, failures .. refused)
    if reply == nil then
      return nil, why, last
    end
    refused = ""
    if #reply.write > 0 or #reply.delete > 0 then
      local written = step("write", json.encode({ write = reply.write, delete = reply.delete }))
      if written.refused then
        return nil, nil, refusal(written)
      end
      for _, line in ipairs(written.not_written) do
        refused = refused .. "\n" .. line
      end
    end
    if #reply.read == 0 then
      break
    end
    add(open, reply.read)
  end
  return true
end

-- The judge's verdicts, with the files its turns were given added to seen: a pass is of those.
local function judge(seen)
  local open = {}
  for _ = 1, JUDGE_TURNS do
    local reply, why, last = turn("judge", open, nil, seen)
    if reply == nil then
      return nil, why, last
    end
    if #reply.verdicts > 0 or #reply.read == 0 then
      return reply.verdicts
    end
    add(open, reply.read)
  end
  return json.array({})
end

local function build()
  local first = step("unit")
  if first.refused then
    return refusal(first)
  end
  local judged, run = 0, 0
  for _, eval in ipairs(first.unit.evals) do
    if eval.method == "judge" then
      judged = judged + 1
    elseif eval.method == "command" then
      run = run + 1
    end
  end

  local function prepare(fresh)
    return refusal(step("prepare", nil, { "--base", input.base, table.unpack(fresh and { "--fresh" } or {}) }))
  end
  local last = prepare(false)
  if last then
    return last
  end

  local failures, why = "", ""
  for _ = 1, ATTEMPTS do
    local wrote, not_written, over = write(failures)
    if over then
      return over
    end
    local taken, checked, verdicts, seen, again
    if wrote then
      taken = step("take")
      if taken.refused then
        return refusal(taken)
      end
      if #taken.files == 0 and run + judged == 0 then
        why = "the builder wrote nothing, and no eval of the unit can be run"
      else
        checked = step("check", nil, { "--base", taken.base, "--tree", taken.tree }, CHECK_MS)
        if checked.refused == "conflict" then
          why, again = checked.why, true
        elseif checked.refused then
          return refusal(checked)
        else
          verdicts, seen = json.array({}), {}
          if judged > 0 then
            local said, not_judged, stop = judge(seen)
            if stop then
              return stop
            end
            verdicts = said or verdicts
            if said == nil then
              notes[#notes + 1] = "The judge of " .. unit .. " gave no verdict: " .. not_judged
            end
          end
        end
      end
    else
      why = not_written
    end

    if verdicts ~= nil then
      local outcomes = json.encode({ commands = json.array(checked.results), checked = checked.checked, verdicts = verdicts,
        given = json.array(seen) })
      local settled = step("settle", outcomes)
      if settled.refused then
        return refusal(settled)
      end
      results = {}
      local said = {}
      for _, each in ipairs(settled.results) do
        if each.status ~= "pass" then
          results[#results + 1] = each
        end
        if each.status == "fail" then
          said[#said + 1] = each.id .. ": " .. (each.detail or "")
        end
      end
      if settled.passed then
        local made = step("commit", outcomes, { "--base", taken.base, "--tree", taken.tree }, CHECK_MS)
        if made.refused == "conflict" or made.refused == "merged" or made.refused == "undoes" then
          why, again, results = made.why, true, made.results or {}
        elseif made.refused then
          return refusal(made)
        else
          results = {}
          if refused ~= "" then
            notes[#notes + 1] = unit .. " was committed without what its builder could not write:" .. refused
          end
          return ended("built", nil, made.commit)
        end
      else
        why = table.concat(said, "\n")
      end
    end

    failures = why
    if again then
      -- The branch holds others' work now: the builder starts again on it.
      local stop = prepare(true)
      if stop then
        return stop
      end
      failures = why .. "\nYour files were dropped. The repository now holds what others built: write yours on top of it."
    end
  end
  return ended("failed", why)
end

local out = build()
return workflow.complete(json.encode({
  state = out.state, why = out.why, commit = out.commit, results = json.array(results), cost_usd = cost,
  notes = json.array(notes),
}))
