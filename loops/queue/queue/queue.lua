-- The queue loop. It briefs every open question and proposal of a project's graph and chooses an option for
-- each, following the accepted decisions that bind it, groups the ones that one principle answers, and stops at one gate for each group. A person approves or rejects the group's
-- recommendation; `forma record` then moves the records of an approved group. The loop decides nothing: no record's
-- status changes before its group's gate is approved, and it writes nothing else to the graph.
--
-- Input: {"project": "<its folder>", "forma": "<the program>"}, which the grants of the run are filled from: the
-- program runs in that folder. `forma queue` starts it, with a deadline that covers a person's wait.

local wf = require("centurion.workflow")

local QUESTIONS = "the queue skill's questions.json"
local QUESTION = "decide-group"
local BATCH = 8
-- The group turn holds every record, its brief and its choice in one request, which Centurion holds to 256 KiB. This
-- leaves room for the skill's text and the schema. A brief is not written yet, and any option may become the choice. The
-- same room holds the records of one brief turn with their decisions.
local MAX_REQUEST_BYTES = 230000
local BRIEF_BYTES = 800
-- A brief turn's reply repeats one option of each record word for word. Centurion refuses a reply over 64 KiB.
local MAX_REPLY_BYTES = 60000
local REPLY_BRIEF_BYTES = 1000
local REPLY_DECISION_BYTES = 50
-- A gate holds 15,000 bytes of a group's records and text. This is what one record may take of it, so that a record
-- alone always fits with its title and recommendation.
local MAX_GATE_RECORD_BYTES = 12500
local REJECT_PROPOSAL = "Reject the proposal."

-- The person's git settings, which a run of a project folder has: there a move is a commit, and a step has an empty
-- home. A graph beside its code is committed by the person, and its run has none.
local input = json.decode(workflow.input())
local users = input.git

local function forma(key, argv)
  table.insert(argv, 1, "forma")
  return json.decode(workflow.activity(key, "centurion.check@1", json.encode({ name = key, argv = json.array(argv) })))
end

local function said(ran)
  return ran.stderr.text ~= "" and ran.stderr.text or "exit " .. tostring(ran.exit_status)
end

-- What a child run that failed said, which is a JSON object, as words.
local function in_words(body)
  local why = tostring(body)
  local failure = string.sub(why, 1, 1) == "{" and json.decode(why) or {}
  if type(failure.cause) == "table" and regex.find(tostring(failure.cause.message), "attempts are used up") ~= nil then
    return "a model turn was lost: the run stopped before its answer came back, and it is not asked again by itself"
  end
  return type(failure.message) == "string" and failure.message or why
end

-- The records of `forma query record` and the decisions they name, or nil and what forma said.
local function read_records(key, argv)
  local ran = forma(key, argv)
  if not ran.passed then
    return nil, said(ran)
  elseif ran.stdout.truncated then
    return nil, "its answer is larger than the grant's max_output_bytes"
  end
  local answer = json.decode(ran.stdout.text)
  return answer.records, answer.decisions or {}
end

-- A file of the queue skill as the program carries it, {"content", "sha256"}, or nil and what forma said.
local function skill_file(key, name)
  local ran = forma(key, { "skill", "show", "--json", "queue", name })
  if not ran.passed or ran.stdout.truncated then
    return nil, said(ran)
  end
  return json.decode(ran.stdout.text)
end

-- The skill declares what it may stop on. The loop asks that question and no other, as the kind of gate it is declared.
local file, unread = skill_file("questions", "questions.json")
if file == nil then
  return wf.fail("questions_unreadable", QUESTIONS .. " could not be read: " .. unread)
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

local records, found = read_records("queue", { "query", "record" })
if records == nil then
  return wf.fail("queue_unreadable", "forma query record failed: " .. found)
end
if #records == 0 then
  local none = json.array({})
  return workflow.complete(json.encode({
    briefs = none, groups = none, moved = none, left = none, changed = none, failed = none, waiting = none,
    oversized = none,
  }))
end

-- The text is measured as the request holds it: JSON inside a JSON string.
local function size_of(value)
  return #json.encode(json.encode(value))
end

local decisions = {}
for at, decision in ipairs(found) do
  decisions[decision.id] = { place = at, bytes = size_of(decision), row = decision }
end

-- The bytes a record adds to a brief turn that already holds the decisions in `held`: its own and those of its other
-- decisions.
local function brief_bytes(record, held)
  local bytes = size_of(record)
  for _, id in ipairs(record.decisions or {}) do
    if not held[id] then
      bytes = bytes + decisions[id].bytes
    end
  end
  return bytes
end

local function longest_option(record)
  local longest = 0
  for _, option in ipairs(record.options or {}) do
    longest = math.max(longest, size_of(option))
  end
  return longest
end

-- The most bytes a record can add to a brief turn's reply.
local function reply_bytes(record)
  local longest = 0
  for _, option in ipairs(record.options or {}) do
    longest = math.max(longest, #json.encode(option))
  end
  return longest + REPLY_BRIEF_BYTES + REPLY_DECISION_BYTES * #(record.decisions or {})
end

-- The most bytes a record can take of its gate's text, with its brief at its longest.
local function gate_bytes(record)
  local longest = 0
  for _, option in ipairs(record.options or {}) do
    longest = math.max(longest, #option)
  end
  local bytes = #record.name + BRIEF_BYTES + longest + #(record.recommend or "")
  for _, id in ipairs(record.decisions or {}) do
    bytes = bytes + #decisions[id].row.name + 100
  end
  return bytes
end

local function fits_alone(record)
  return size_of(record) + BRIEF_BYTES + longest_option(record) <= MAX_REQUEST_BYTES
    and brief_bytes(record, {}) <= MAX_REQUEST_BYTES
    and reply_bytes(record) <= MAX_REPLY_BYTES
    and gate_bytes(record) <= MAX_GATE_RECORD_BYTES
end

-- The oldest records that fit are taken, and the rest wait for another run. A record that fits no turn or no gate of its own
-- with its decisions is left out and reported: it is never briefed without them.
local taken, waiting, oversized, bytes = {}, {}, {}, 0
for _, record in ipairs(records) do
  if not fits_alone(record) then
    oversized[#oversized + 1] = record.id
  else
    bytes = bytes + size_of(record) + BRIEF_BYTES + longest_option(record)
    if bytes <= MAX_REQUEST_BYTES then
      taken[#taken + 1] = record
    else
      waiting[#waiting + 1] = record.id
    end
  end
end
records = taken
if #records == 0 then
  return wf.fail("record_too_long", "no record fits one model turn and one gate with its decisions; the oldest is " .. oversized[1])
end

-- The skill is read when the run starts, so the loop follows the plugin's own file and holds no copy of it. A turn's run
-- is given it, and holds a model and nothing else.
local skill, problem = skill_file("skill", "SKILL.md")
if skill == nil then
  return wf.fail("skill_unreadable", "the queue skill could not be read: " .. problem)
end
local CHILD_GRANTS = { "turn.call" }

wf.phase("Brief")
local items, by_id = {}, {}
local batch, held, batch_bytes, batch_reply = {}, {}, 0, 0
local function close_batch()
  local given = {}
  for id in pairs(held) do
    given[#given + 1] = decisions[id]
  end
  table.sort(given, function(a, b) return a.place < b.place end)
  for at, decision in ipairs(given) do
    given[at] = decision.row
  end
  local input = { records = json.array(batch), decisions = json.array(given), skill = skill }
  items[#items + 1] = { key = "batch-" .. #items + 1, input = json.encode(input) }
  batch, held, batch_bytes, batch_reply = {}, {}, 0, 0
end
for _, record in ipairs(records) do
  by_id[record.id] = record
  local full = #batch == BATCH or batch_bytes + brief_bytes(record, held) > MAX_REQUEST_BYTES
    or batch_reply + reply_bytes(record) > MAX_REPLY_BYTES
  if #batch > 0 and full then
    close_batch()
  end
  batch_bytes = batch_bytes + brief_bytes(record, held)
  batch_reply = batch_reply + reply_bytes(record)
  batch[#batch + 1] = record
  for _, id in ipairs(record.decisions or {}) do
    held[id] = true
  end
end
close_batch()
workflow.children("briefs", {
  workflow = "forma/queue-brief@1",
  items = items,
  concurrency = 4,
  on_failure = "collect_all",
  grants = CHILD_GRANTS,
})
local briefs = {}
for _, item in ipairs(items) do
  local status, body = workflow.child_result("briefs", item.key)
  if status ~= "completed" then
    return wf.fail("brief_failed", "the briefs of " .. item.key .. " ended " .. status .. ": " .. in_words(body))
  end
  local done = json.decode(body)
  for _, each in ipairs(done.briefs) do
    briefs[#briefs + 1] = each
    by_id[each.id].brief = each.brief
    by_id[each.id].choice = each.choice
    if each.follows ~= nil then
      local names = {}
      for at, id in ipairs(each.follows) do
        names[at] = decisions[id].row.name
      end
      by_id[each.id].follows = json.array(names)
    end
  end
end

wf.phase("Group")
local grouped = json.decode(workflow.child("groups", "forma/queue-group@1",
  json.encode({ records = json.array(records), skill = skill }), { grants = CHILD_GRANTS }))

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
    for _, name in ipairs(record.follows or {}) do
      lines[#lines + 1] = "Follows the decision " .. name
    end
    if record.recommend ~= nil and record.recommend ~= member.choice then
      lines[#lines + 1] = "The asker recommended: " .. record.recommend
    end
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

-- What became of a record forma did not move: "moved", "changed" or "failed". The runner repeats a command that a crash
-- cut off, and forma refuses a move it already made, so a refusal can mean that the record is where it should be.
local function outcome_of(key, record, target, choice)
  local found = read_records(key, { "query", "record", record.id })
  if found == nil then
    return "failed"
  end
  local now = found[1]
  if now.status == target and now.text == record.text and (record.kind ~= "question" or now.answer == choice) then
    return "moved"
  end
  return now.hash ~= record.hash and "changed" or "failed"
end

-- A record that cannot be moved is reported and the run goes on, so one failure does not cost the answers of the others.
wf.phase("Decide")
local moved, left, changed, failed = {}, {}, {}, {}
-- What the program wrote and could not commit, and the specs it left because a person wrote them.
local not_committed, specs_left = {}, {}
for at, group in ipairs(grouped.groups) do
  local approved, answer = wf.gate(question.gate .. "-" .. at, summary_of(group, at, #grouped.groups))
  group.gate, group.approved = answer.key, approved
  for index, member in ipairs(group.records) do
    local record = by_id[member.id]
    if not approved then
      left[#left + 1] = member.id
    else
      -- The person approved what the brief described. With the hash, forma moves the record only if it, the nodes it is
      -- about and the decisions that bind it still say that.
      local target = target_of(record, member.choice)
      local key = "group-" .. at .. ".record-" .. index
      local argv = { "record", "--if-hash", record.hash, member.id, target }
      if record.kind == "question" then
        table.insert(argv, 2, "--answer")
        table.insert(argv, 3, member.choice)
      end
      if users ~= nil then
        for at_word, each in ipairs({ "--commit", "--git", users }) do
          table.insert(argv, 1 + at_word, each)
        end
      end
      local ran = forma(key, argv)
      local outcome = ran.passed and "moved" or outcome_of(key .. ".check", record, target, member.choice)
      if outcome == "moved" and users ~= nil and not ran.passed then
        -- A command that ended between the move and its commit: asked again, it commits what is left.
        local again = { "record", "--commit", "--git", users, record.id, target }
        if record.kind == "question" then
          table.insert(again, 2, "--answer=" .. member.choice)
        end
        local mended = forma(key .. ".commit", again)
        if mended.passed then
          ran = mended
        end
      end
      if outcome == "moved" then
        moved[#moved + 1] = { id = member.id, status = target, choice = member.choice }
        if users ~= nil and not ran.passed then
          not_committed[#not_committed + 1] = record.name .. " is " .. target .. " and may not be committed: " .. said(ran)
        end
      elseif outcome == "changed" then
        changed[#changed + 1] = member.id
      else
        local refused = { id = member.id, error = said(ran) }
        if users ~= nil then
          -- What was approved, for the words that give it by hand.
          refused.status, refused.hash = target, record.hash
          if record.kind == "question" then
            refused.choice = member.choice
          end
        end
        failed[#failed + 1] = refused
      end
    end
  end
end

-- A build reads the specs, and an answer changes them: those that are missing or stale are written and committed.
if users ~= nil and #moved > 0 and #not_committed == 0 then
  local ran = forma("specs", { "spec", "--commit", "--json", "--git", users })
  if ran.passed and not ran.stdout.truncated then
    specs_left = json.decode(ran.stdout.text).left
  else
    not_committed[#not_committed + 1] = "the specs are not written: " .. said(ran)
  end
end

return workflow.complete(json.encode({
  project = input.project,
  not_committed = json.array(not_committed),
  specs_left = json.array(specs_left),
  briefs = json.array(briefs),
  groups = json.array(grouped.groups),
  moved = json.array(moved),
  left = json.array(left),
  changed = json.array(changed),
  failed = json.array(failed),
  waiting = json.array(waiting),
  oversized = json.array(oversized),
  skill_sha256 = skill.sha256,
}))
