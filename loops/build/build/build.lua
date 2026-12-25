-- Build: builds the units of a project's graph in the waves of its build plan, and commits each that passes its evals to a
-- new branch of its repository. Nothing is written in a repository and no model is called before a person approves what
-- is to be built. Nothing is merged, pushed or deleted.
--
-- Input: {"project": "<the project's ID>", "node": "" or a node or cluster to build for, "max_cost_usd": 10}
--
-- The plan and the evals come from `forma build-step plan`. Each unit of a wave is a child run of forma/build-unit, a few
-- at a time; a unit that fails stops the units that require it, and no other.
--
-- This file is written into Forma's home with the paths of the forma program and of the home. The run may execute that
-- program alone.

local wf = require("centurion.workflow")

local FORMA = "/REPLACE/WITH/FORMA/PROGRAM"
local HOME = "/REPLACE/WITH/FORMA/HOME"
local UNIT = "forma/build-unit@1"

--[[common]]

local DEFAULT_COST, LEAST_COST, MOST_COST = 10, 0.05, 50
-- record runs the commands of the units built before again, each with a limit of its own.
local CHECK_MS = 3600000
local AT_ONCE = 4
-- A run owns at most 64 child runs, and each unit is one.
local MOST_UNITS = 60

local input = json.decode(workflow.input())
local project = input.project
local node = input.node or ""
local max_cost = input.max_cost_usd or DEFAULT_COST
if type(max_cost) ~= "number" or max_cost < LEAST_COST or max_cost > MOST_COST then
  return wf.fail("bad_input", "max_cost_usd is a number from " .. LEAST_COST .. " to " .. MOST_COST)
end

local function step(argv, stdin, deadline)
  return forma_step("build-step", project, argv, stdin, deadline, true)
end

wf.phase("Plan")
local plan = step({ "plan", table.unpack(node ~= "" and { "--node", node } or {}) })
if plan.refused then
  return wf.fail(plan.refused, plan.why)
end

local count = 0
for _, wave in ipairs(plan.waves) do
  count = count + #wave
end
if count == 0 then
  return workflow.complete(json.encode({ project = project, state = "nothing", summary = plan.summary }))
elseif count > MOST_UNITS then
  return wf.fail("too_large", count .. " units are more than one build takes (" .. MOST_UNITS .. "): build a part with --node")
end

local approved = wf.gate("begin-1", plan.summary .. "\n" .. string.format(
  "The models cost at most %.2f USD in all: a unit is tried 3 times at most, and one turn costs at most 1 USD. Approve to start.", max_cost))
if not approved then
  return workflow.complete(json.encode({ project = project, state = "not_started" }))
end

local base = {}
for _, r in ipairs(plan.repositories) do
  base[r.name] = r.base
end

local cost, stopped, no_money = 0, nil, false
local built, failed, blocked, notes, failures = {}, {}, {}, {}, {}
local done = {}
for _, name in ipairs(plan.built) do
  done[name] = true
end

-- Every eval of a unit that is not committed, as a result: what it did, or a skip.
local function left(u, results, why)
  local said = {}
  for _, each in ipairs(results or {}) do
    said[each.id] = each
  end
  local own = {}
  for _, eval in ipairs(u.evals) do
    own[eval.id] = true
    local each = said[eval.id]
    failures[#failures + 1] = each and { id = eval.id, status = each.status, detail = each.detail }
      or { id = eval.id, status = "skip", detail = why }
  end
  -- An accept line of another unit that this one completed, and did not pass.
  for _, each in ipairs(results or {}) do
    if not own[each.id] and each.status == "fail" then
      failures[#failures + 1] = { id = each.id, status = each.status, detail = each.detail }
    end
  end
end

for number, wave in ipairs(plan.waves) do
  wf.phase("Wave " .. number)
  local ready = {}
  for _, u in ipairs(wave) do
    local on = nil
    for _, required in ipairs(u.waits) do
      if not done[required] then
        on = on or required
      end
    end
    if stopped ~= nil or no_money then
      left(u, nil, "the build stopped before it")
    elseif on ~= nil then
      blocked[#blocked + 1] = { unit = u.unit, on = on }
      left(u, nil, "not built: it requires " .. on .. ", which is not built")
    else
      ready[#ready + 1] = u
    end
  end
  local share = #ready > 0 and math.floor((max_cost - cost) / #ready * 100) / 100 or 0
  if #ready > 0 and share < LEAST_COST then
    no_money = true
    for _, u in ipairs(ready) do
      left(u, nil, "not built: the cost limit is reached")
    end
  elseif #ready > 0 then
    local items = {}
    for at, u in ipairs(ready) do
      items[at] = { key = "u" .. at, input = json.encode({
        project = project, unit = u.unit, graph = plan.graph, branch = plan.branch, base = base[u.repository],
        budget_usd = share, git = input.git, env = input.env,
      }) }
    end
    local group = next_key("building")
    workflow.children(group, {
      workflow = UNIT, items = items, concurrency = AT_ONCE, on_failure = "collect_all", grants = { "process.exec", "turn.call" },
    })
    for at, u in ipairs(ready) do
      local status, body = workflow.child_result(group, "u" .. at)
      if status ~= "completed" then
        -- What it spent is not known: all it was allowed is counted.
        cost = cost + share
        failed[#failed + 1] = { unit = u.unit, why = "its run ended " .. status }
        left(u, nil, "not built: its run ended " .. status)
      else
        local made = json.decode(body)
        cost = cost + made.cost_usd
        for _, line in ipairs(made.notes) do
          notes[#notes + 1] = line
        end
        if made.state == "built" then
          done[u.unit] = true
          built[#built + 1] = { unit = u.unit, repository = u.repository, commit = made.commit }
        else
          failed[#failed + 1] = { unit = u.unit, why = made.why }
          left(u, made.results, "not built: " .. made.why)
          if made.state == "stop" then
            stopped = made.why
          elseif made.state == "cost" then
            no_money = true
          end
        end
      end
    end
  end
end

wf.phase("End")
local recorded = step({ "record", "--graph", plan.graph, "--branch", plan.branch }, json.encode({ results = json.array(failures), only = plan.only and json.array(plan.only) }), CHECK_MS)
if recorded.refused then
  notes[#notes + 1] = "The results were not recorded: " .. recorded.why
end
for _, line in ipairs(recorded.broken or {}) do
  notes[#notes + 1] = line
end
step({ "clean", "--branch", plan.branch })

local repositories = {}
for at, r in ipairs(plan.repositories) do
  repositories[at] = { name = r.name, path = r.path }
end
-- The sandbox's strings have no pattern functions.
local function first_line(why)
  for at = 1, #why do
    if why:sub(at, at) == "\n" then
      return why:sub(1, at - 1)
    end
  end
  return why
end
if stopped ~= nil then
  return wf.fail("stopped", string.format("%s (%d units were committed to %s before; %.2f USD spent)",
    stopped, #built, plan.branch, cost))
elseif #built == 0 and #failed > 0 and not no_money then
  return wf.fail("nothing_built", string.format("no unit passed: %s: %s; %.2f USD spent", failed[1].unit, first_line(failed[1].why), cost))
end
return workflow.complete(json.encode({
  project = project, state = no_money and "stopped_at_cost" or "done", branch = plan.branch,
  repositories = json.array(repositories), built = json.array(built), failed = json.array(failed), blocked = json.array(blocked),
  notes = json.array(notes), pass = recorded.pass, fail = recorded.fail, skip = recorded.skip,
  cost_usd = cost, max_cost_usd = max_cost,
}))
