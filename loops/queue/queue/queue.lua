-- The queue loop. It briefs every open question and proposal of a project's graph, groups the ones that ask for the
-- same kind of decision, and stops at one gate for each group. A person approves or rejects the group's
-- recommendation; `forma record` then moves the records of an approved group. The loop decides nothing: no record's
-- status changes before its group's gate is approved, and it writes nothing else to the graph.
--
-- Input: {}. The project, the forma program and the forma checkout are in the bundle's grants, which loops/install.py
-- fills in. Start it with `centurion delivery start`, whose deadline covers a person's wait.

local wf = require("centurion.workflow")

local QUESTIONS = "plugins/forma/skills/queue/questions.json"
local QUESTION = "decide-group"
local BATCH = 8
local MAX_BATCHES = 64
local REJECT_PROPOSAL = "Reject the proposal."

local function forma(key, argv)
  table.insert(argv, 1, "forma")
  return json.decode(workflow.activity(key, "centurion.check@1", json.encode({ name = key, argv = json.array(argv) })))
end

local function said(ran)
  return ran.stderr.text ~= "" and ran.stderr.text or "exit " .. tostring(ran.exit_status)
end

-- The records of `forma query record`, or nil and what forma said.
local function read_records(key, argv)
  local ran = forma(key, argv)
  if not ran.passed then
    return nil, said(ran)
  elseif ran.stdout.truncated then
    return nil, "its answer is larger than the grant's max_output_bytes"
  end
  return json.decode(ran.stdout.text).records
end

-- The skill declares what it may stop on. The loop asks that question and no other, as the kind of gate it is declared.
local file = json.decode(workflow.activity("questions", "centurion.read_file@1", json.encode({ path = QUESTIONS })))
if file.outcome ~= "read" or file.truncated then
  return wf.fail("questions_unreadable", QUESTIONS .. " could not be read whole: " .. file.outcome)
end
local question = nil
for _, each in ipairs(json.decode(file.content).questions) do
  if each.id == QUESTION then
    question = each
  end
end
if question == nil or question.gate ~= "approval" then
  return wf.fail("question_not_declared", QUESTIONS .. " does not declare " .. QUESTION .. " as an approval")
end

local records, problem = read_records("queue", { "query", "record" })
if records == nil then
  return wf.fail("queue_unreadable", "forma query record failed: " .. problem)
end
if #records == 0 then
  local none = json.array({})
  return workflow.complete(json.encode({ briefs = none, groups = none, moved = none, left = none, changed = none }))
end
if #records > BATCH * MAX_BATCHES then
  return wf.fail("queue_too_long", #records .. " records wait, and one run takes at most " .. BATCH * MAX_BATCHES)
end

local CHILD_GRANTS = { "turn.call", "workspace.read" }

wf.phase("Brief")
local items, by_id = {}, {}
for first = 1, #records, BATCH do
  local batch = {}
  for at = first, math.min(first + BATCH - 1, #records) do
    by_id[records[at].id] = records[at]
    batch[#batch + 1] = records[at]
  end
  items[#items + 1] = { key = "batch-" .. #items + 1, input = json.encode({ records = json.array(batch) }) }
end
workflow.children("briefs", {
  workflow = "forma-queue-brief@1",
  items = items,
  concurrency = 4,
  on_failure = "collect_all",
  grants = CHILD_GRANTS,
})
local briefs, skill_sha256 = {}, nil
for _, item in ipairs(items) do
  local status, body = workflow.child_result("briefs", item.key)
  if status ~= "completed" then
    return wf.fail("brief_failed", "the briefs of " .. item.key .. " ended " .. status .. ": " .. tostring(body))
  end
  local done = json.decode(body)
  skill_sha256 = skill_sha256 or done.skill_sha256
  if done.skill_sha256 ~= skill_sha256 then
    return wf.fail("skill_changed", "the queue skill changed while the run was briefing")
  end
  for _, each in ipairs(done.briefs) do
    briefs[#briefs + 1] = each
    by_id[each.id].brief = each.brief
  end
end

wf.phase("Group")
local grouped = json.decode(workflow.child("groups", "forma-queue-group@1", json.encode({ records = json.array(records) }),
  { grants = CHILD_GRANTS }))
if grouped.skill_sha256 ~= skill_sha256 then
  return wf.fail("skill_changed", "the queue skill changed between the briefs and the groups")
end

local function summary_of(group, at, total)
  local lines = {
    "Group " .. at .. " of " .. total .. ": " .. group.title,
    "",
    group.recommendation,
    "",
    group.undo == "unstated" and "To undo: not stated, because it holds only proposals."
      or "To undo: " .. group.undo .. ", the cost of its most expensive record.",
  }
  for _, member in ipairs(group.records) do
    local record = by_id[member.id]
    lines[#lines + 1] = ""
    lines[#lines + 1] = record.name .. " (" .. record.kind .. (record.undo and ", undo " .. record.undo or "") .. ")"
    lines[#lines + 1] = record.brief
    lines[#lines + 1] = "Recommended: " .. member.choice
  end
  lines[#lines + 1] = ""
  lines[#lines + 1] = question.asks .. " Approving takes the recommended option of each record. Rejecting leaves them all open."
  return table.concat(lines, "\n")
end

local function target_of(record, choice)
  if record.kind == "question" then
    return "answered"
  end
  return choice == REJECT_PROPOSAL and "rejected" or "accepted"
end

wf.phase("Decide")
local moved, left, changed = {}, {}, {}
for at, group in ipairs(grouped.groups) do
  local approved, answer = wf.gate(question.gate .. "-" .. at, summary_of(group, at, #grouped.groups))
  group.gate, group.approved = answer.key, approved
  if not approved then
    for _, member in ipairs(group.records) do
      left[#left + 1] = member.id
    end
  else
    -- The person approved what the brief described. A record that is no longer that one keeps its status.
    local now
    now, problem = read_records("group-" .. at .. ".read", { "query", "record" })
    if now == nil then
      return wf.fail("queue_unreadable", "group " .. at .. " was approved and none of it moved: forma query record failed: " .. problem)
    end
    local hashes = {}
    for _, record in ipairs(now) do
      hashes[record.id] = record.hash
    end
    for index, member in ipairs(group.records) do
      local record = by_id[member.id]
      if hashes[member.id] ~= record.hash then
        changed[#changed + 1] = member.id
      else
        local target = target_of(record, member.choice)
        local key = "group-" .. at .. ".record-" .. index
        local ran = forma(key, { "record", member.id, target })
        if not ran.passed then
          -- The runner may repeat a command after a crash, and forma refuses a move that was already made.
          local after = read_records(key .. ".check", { "query", "record", member.id })
          if after == nil or after[1].status ~= target then
            return wf.fail("record_failed", "forma did not move " .. record.name .. " to " .. target .. ": " .. said(ran))
          end
        end
        moved[#moved + 1] = { id = member.id, status = target, choice = member.choice }
      end
    end
  end
end

return workflow.complete(json.encode({
  briefs = json.array(briefs),
  groups = json.array(grouped.groups),
  moved = json.array(moved),
  left = json.array(left),
  changed = json.array(changed),
  skill_sha256 = skill_sha256,
}))
