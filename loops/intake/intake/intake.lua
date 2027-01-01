-- The intake loop. It works each new drop of a project's inbox into the graph, one after another: a model turn drafts edits,
-- `forma propose --edits` makes them in a copy, checks them, marks each part stated or inferred and keeps the result as
-- an open proposal, and the run stops at a gate. Approved, `forma record` applies the change set. Rejected, the notes stay
-- on the proposal and the drop is new again. Before a gate is approved the loop writes the open proposal and the drop's
-- status to the graph, and nothing else.
--
-- Input: {"project": "<its folder>", "forma": "<the program>", "options": {"max_cost_usd": 10}, "git": "<the person's
-- git settings, as JSON>"}. The grants of the run are filled from the folder and the program: the program runs in that
-- folder. A step has an empty home, so in a Forma project folder, where applying a change is a commit, the settings are
-- read by the command the person types: `forma intake`, which starts the loop with a deadline that covers a person's
-- wait, and `forma intake --start-input`, which prints this input for a start by hand. A graph beside its code is
-- committed by the person, and its run has no "git".

local wf = require("centurion.workflow")

local QUESTIONS = "the steer skill's questions.json"
-- The files the steer skill refers to, as `forma skill show` names them.
local REFERENCES = { { "author" }, { "steer", "references/graph-format.md" } }
-- A draft's run has two model turns of at most 2 USD each, and is not started on less than one turn can use.
local TURN_BUDGET, DRAFT_BUDGET, LEAST_BUDGET = 2, 4, 0.05
local QUESTION = "accept-edits"
local MAX_DROPS = 10
-- How often one drop may be drafted: once, again with answers, and again after the program refused it.
local MAX_DRAFTS = 4
local MAX_REFUSED = 1
-- What a draft turn holds beside the drop and the graph is the skills' text, the schema and an earlier reply. Centurion
-- holds a request to 256 KiB.
local MAX_REQUEST_BYTES = 150000
-- A gate's text is at most 16 KiB.
local MAX_GATE_BYTES = 15000
local MAX_ITEM_BYTES = 400
-- A check is shown whole or not at all, and one longer than this is not.
local MAX_CHECK_BYTES = 1500
-- The names of the nodes with no check.
local MAX_NAMES_BYTES = 1000

local function forma(key, argv, stdin)
  table.insert(argv, 1, "forma")
  return json.decode(workflow.activity(key, "centurion.check@1",
    json.encode({ name = key, argv = json.array(argv), stdin = stdin })))
end

local function said(ran)
  if ran.stderr.text ~= "" then
    return ran.stderr.text
  end
  if type(ran.exit_status) ~= "number" then
    return "forma was stopped before it ended"
  end
  return "exit " .. tostring(ran.exit_status)
end

local input = json.decode(workflow.input())
local users = input.git
local max_cost = input.options.max_cost_usd
-- The input contract admits other members, so a limit given beside "options" would be left unread.
if input.max_cost_usd ~= nil then
  return wf.fail("bad_input", "max_cost_usd is given in \"options\"")
end

-- argv of `forma record` with the person's git settings, when the run has them.
local function as_the_person(argv)
  if users ~= nil then
    table.insert(argv, 2, "--git")
    table.insert(argv, 3, users)
  end
  return argv
end

-- What a forma command answers in JSON, or nil and what it said.
local function ask_forma(key, argv)
  local ran = forma(key, argv)
  if not ran.passed then
    return nil, said(ran)
  elseif ran.stdout.truncated then
    return nil, "its answer is larger than the grant's max_output_bytes"
  end
  return json.decode(ran.stdout.text)
end

-- A file of a skill as the program carries it, {"content", "sha256"}, or nil and what forma said.
local function skill_file(key, skill, name)
  return ask_forma(key, { "skill", "show", "--json", skill, name })
end

-- The skill declares what it may stop on. The loop asks those questions and no other, as the kind of gate each is declared.
local file, problem = skill_file("questions", "steer", "questions.json")
if file == nil then
  return wf.fail("questions_unreadable", QUESTIONS .. " could not be read: " .. problem)
end
local questions = {}
for _, each in ipairs(json.decode(file.content).questions) do
  questions[each.id] = each
end
if questions[QUESTION] == nil or questions[QUESTION].gate ~= "approval" then
  return wf.fail("question_not_declared", QUESTIONS .. " does not declare " .. QUESTION .. " as an approval")
end

local inbox, unread = ask_forma("inbox", { "query", "inbox" })
if inbox == nil then
  return wf.fail("inbox_unreadable", "forma query inbox failed: " .. unread)
end
local drops, waiting = {}, {}
for _, drop in ipairs(inbox.inbox) do
  if drop.status == "new" then
    if #drops < MAX_DROPS then
      drops[#drops + 1] = drop
    else
      waiting[#waiting + 1] = drop.name
    end
  end
end

-- What would stop an approved change from being committed is told before a model is paid and a person is asked.
if #drops > 0 then
  local ran = forma("ready", as_the_person({ "record", "--ready" }))
  if not ran.passed then
    return wf.fail("cannot_commit", "an approved change could not be committed: " .. said(ran)
      .. (users == nil and "Start the run with forma intake, which gives it your git name and email." or ""))
  end
end

local cost, skill_sha256 = 0, nil
-- The part of "cost" that no turn reported, and how the last turn that gave nothing ended.
local unknown, model_failed = 0, nil

-- What a gate says the run has spent.
local function spent()
  local of = string.format(" of at most %.2f.", max_cost)
  if unknown <= 0 then
    return "Spent so far: " .. string.format("%.2f USD", cost) .. of
  end
  local known = cost - unknown
  local reported = known < 0.005 and "" or string.format(" %.2f USD was reported,", known)
  return "Spent so far: unknown," .. reported .. string.format(" at most %.2f USD", cost) .. of
end

-- text as one word of a shell's command line.
local function word(text)
  local out, plain = {}, text ~= ""
  for at = 1, #text do
    local byte = string.sub(text, at, at)
    plain = plain and (byte >= "a" and byte <= "z" or byte >= "A" and byte <= "Z" or byte >= "0" and byte <= "9"
      or byte == "/" or byte == "." or byte == "_" or byte == "-")
    out[at] = byte == "'" and "'\\''" or byte
  end
  return plain and text or "'" .. table.concat(out) .. "'"
end

local gates = {}
local function gate(kind, summary)
  gates[kind] = (gates[kind] or 0) + 1
  return wf.gate(kind .. "-" .. gates[kind], summary)
end

local function lines_of(span)
  return span.first == span.last and "line " .. span.first or "lines " .. span.first .. " to " .. span.last
end

local function quoted(drop, span)
  local out = {}
  for at = span.first, span.last do
    out[#out + 1] = "  " .. at .. ": " .. drop.lines[at].text
  end
  return table.concat(out, "\n")
end

local function cut(text, bytes)
  if #text <= bytes then
    return text
  end
  -- Not in the middle of a character: a byte from 128 to 191 goes on with the one before it.
  local at = bytes
  while at > 0 and string.byte(text, at + 1) >= 128 and string.byte(text, at + 1) < 192 do
    at = at - 1
  end
  return string.sub(text, 1, at) .. " [cut]"
end

-- text on one line, for a gate: what a model wrote cannot start a line that reads as one of the gate's own. Each line
-- break and other control character becomes a space. Centurion holds no gate with one of those but a line feed.
local function one_line(text)
  return (regex.gsub(text, [==[\r\n|[\x00-\x1f\x7f-\x{9f}\x{2028}\x{2029}]]==], " "))
end

local VERB = { add = "Adds", change = "Changes", remove = "Removes" }

-- A line for each node that a change set adds, changes or removes: its kind, its name and, where the change gives them,
-- the words that say what it is.
local function in_short(made)
  local says = {}
  for _, item in ipairs(made.report.items or {}) do
    if item.part == "intent" or item.part == "text" and says[item.name] == nil then
      says[item.name] = item.value
    end
  end
  local lines = {}
  for _, each in ipairs({ { "add", "added" }, { "change", "changed" }, { "remove", "removed" } }) do
    for _, node in ipairs(made.report.impact.nodes[each[2]]) do
      local line = "- " .. VERB[each[1]] .. " " .. node.kind .. " " .. node.name
      if says[node.name] ~= nil then
        line = line .. ": " .. says[node.name]
      end
      lines[#lines + 1] = cut(one_line(line), MAX_ITEM_BYTES)
    end
  end
  return lines
end

-- What the person is shown of a change set. The lists are cut when they do not fit one gate, and it says so and where the whole is.
local function summary_of(drop, made)
  local head = {
    "Change set " .. one_line(made.name) .. ", from the drop " .. drop.name,
    "",
    one_line(made.text),
    "",
    "To undo: " .. made.undo,
  }
  local impact = made.report.impact
  head[#head + 1] = "Nodes: " .. #impact.nodes.added .. " added, " .. #impact.nodes.changed .. " changed, "
    .. #impact.nodes.removed .. " removed."
  -- A unit or an eval that the change adds was never built or run: it is not stale, and there is nothing to redo.
  local new, stale, redo = {}, 0, 0
  for _, node in ipairs(impact.nodes.added) do
    new[node.id] = true
  end
  for _, unit in ipairs(impact.units) do
    stale = stale + (new[unit.id] and 0 or 1)
  end
  for _, eval in ipairs(impact.evals) do
    redo = redo + (eval.why == "added" and 0 or 1)
  end
  if stale + redo > 0 then
    head[#head] = head[#head] .. " Units gone stale: " .. stale .. ". Evals to redo: " .. redo .. "."
  end
  if not made.applies then
    head[#head + 1] = "It cannot be accepted as the graph is now: " .. cut(one_line(made.why), 1000)
  end
  for _, name in ipairs(made.report.answers or {}) do
    head[#head + 1] = "It decides the open question " .. one_line(name) .. ". Accepting marks it answered."
  end
  for _, name in ipairs(made.report.replaces or {}) do
    head[#head + 1] = "It replaces the decision " .. one_line(name) .. ". Accepting marks that one superseded."
  end
  local foot = {
    "",
    spent(),
    "The whole difference: " .. word(input.forma) .. " query " .. word(input.project) .. " record " .. made.id,
    questions[QUESTION].asks .. " Approving applies all of it. Rejecting applies none, keeps your reason with it and makes the drop new again.",
  }

  -- The checks are apart: a build is held to them, and they have the room first. Among them and among the rest, what
  -- was made up comes first: it is what a person has to judge.
  local rows, check_rows, long, stated = {}, {}, 0, 0
  local function part_rows(checks, mark, title, tag)
    for _, item in ipairs(made.report.items or {}) do
      if (item.check == true) == checks and item.mark == mark then
        if title ~= nil then
          rows[#rows + 1], title = title, nil
        end
        local row = one_line("- " .. tag .. VERB[item.does] .. " " .. item.name .. " " .. item.part .. ": " .. item.value)
        local whole = #row <= MAX_CHECK_BYTES
        if not checks then
          row = cut(row, MAX_ITEM_BYTES)
        end
        if mark == "stated" then
          -- Cut on its own, so that a long part never hides the words it is judged by.
          row = row .. "\n  " .. lines_of(item) .. ": \"" .. cut(one_line(item.words), MAX_ITEM_BYTES) .. "\""
          stated = stated + 1
        end
        if not checks then
          rows[#rows + 1] = row
        elseif whole then
          check_rows[#check_rows + 1] = row
        else
          long = long + 1
        end
      end
    end
  end
  part_rows(true, "inferred", nil, "[inferred] ")
  part_rows(true, "stated", nil, "[stated] ")
  local spans = made.unplaced or {}
  if #spans > 0 then
    rows[#rows + 1] = "\nLines of the drop it did not use:"
    for _, span in ipairs(spans) do
      rows[#rows + 1] = cut(quoted(drop, span), MAX_ITEM_BYTES)
    end
  end
  part_rows(false, "inferred", "\nInferred, not in the drop:", "")
  part_rows(false, "stated", "\nStated in the drop:", "")
  head[#head + 1] = "Parts: " .. stated .. " stated in the drop, " .. #(made.report.items or {}) - stated .. " inferred."
  local unchecked = made.report.unchecked or {}
  if #unchecked > 0 then
    -- Cut between names, and the rest counted.
    local names, named, bytes = {}, 0, 0
    for _, name in ipairs(unchecked) do
      bytes = bytes + #name + 2
      if bytes > MAX_NAMES_BYTES and named > 0 then
        break
      end
      named = named + 1
      names[named] = name
    end
    local more = named < #unchecked and ", and " .. #unchecked - named .. " more" or ""
    head[#head + 1] = "No check yet on: " .. one_line(table.concat(names, ", ")) .. more .. ". To give one, reject "
      .. "with a note that says what must hold and run forma intake again; or approve, and the forma:gap-check skill "
      .. "proposes one."
  end

  local room = MAX_GATE_BYTES - #table.concat(head, "\n") - #table.concat(foot, "\n") - 100
  -- The checks take their room first. A line is kept for what is said of those that are left out.
  local checks, shown_checks = {}, 0
  local total = #check_rows + long
  local whole_difference = word(input.forma) .. " query " .. word(input.project) .. " record " .. made.id
  if total > 0 then
    room = room - #whole_difference - 120
    for _, row in ipairs(check_rows) do
      if #row + 1 > room then
        break
      end
      room = room - #row - 1
      shown_checks = shown_checks + 1
      checks[shown_checks] = row
    end
    if shown_checks < total then
      head[#head + 1] = total - shown_checks .. " of the " .. total .. " checks are not shown here. All of them, whole: "
        .. whole_difference
    end
  end
  -- Before the fields, what each node is. It takes the room that the fields leave, or a quarter when they do not fit.
  local needed = 0
  for _, row in ipairs(rows) do
    needed = needed + #row + 1
  end
  local short = in_short(made)
  local fits = needed <= room
  local spare = fits and room - needed or room // 4
  local function left_out(count)
    return "- and " .. count .. " more node" .. (count == 1 and "" or "s") .. (fits and ", in the rows below" or ", not listed here")
  end
  local listed = 0
  local function add(line)
    local text = (listed == 0 and "\nIn short:\n" or "") .. line
    head[#head + 1] = text
    spare, room = spare - #text - 1, room - #text - 1
  end
  for at, line in ipairs(short) do
    -- Room is kept for the line that says how many are left out.
    local keep = at < #short and #left_out(#short - at) + 1 or 0
    if (listed == 0 and #"\nIn short:\n" or 0) + #line + 1 + keep > spare then
      break
    end
    add(line)
    listed = listed + 1
  end
  if listed < #short then
    add(left_out(#short - listed))
  end
  if shown_checks > 0 then
    head[#head + 1] = "\nChecks, what a build is held to:"
    for _, row in ipairs(checks) do
      head[#head + 1] = row
    end
  end
  local shown = 0
  for _, row in ipairs(rows) do
    if #row + 1 > room then
      break
    end
    room = room - #row - 1
    head[#head + 1] = row
    shown = shown + 1
  end
  if shown < #rows then
    head[#head + 1] = "\nNot shown here: " .. #rows - shown .. " more rows."
  end
  for _, line in ipairs(foot) do
    head[#head + 1] = line
  end
  return table.concat(head, "\n")
end

-- Asks what the draft must know. Returns the answers, or nil when the person gave none.
local function ask_person(drop, asks)
  local answers = {}
  for at, ask in ipairs(asks) do
    local text = table.concat({
      "A question about the drop " .. drop.name .. ", " .. lines_of(ask) .. ":",
      cut(quoted(drop, ask), 6000),
      "",
      one_line(ask.question),
      "",
      spent(),
      "",
      "Answer in words: an approval takes your words as the answer. On forma intake's screen press a, write the "
        .. "answer as the reason and confirm. Without a screen run centurion gate approve <run> --note \"<your answer>\". "
        .. "Rejecting, or approving with no note, leaves the drop as it is.",
    }, "\n")
    local approved, answer = gate(questions[ask.id].gate, text)
    if not approved or answer.reason == nil or answer.reason == "" then
      return nil
    end
    answers[at] = { question = ask.question, answer = answer.reason }
  end
  return answers
end

local CHILD_GRANTS = { "turn.call" }

-- The skills are read when the run first drafts, so the loop follows the plugin's own files and holds no copy of them. A
-- draft's run is given them, and holds a model and nothing else.
local skills = nil
local function read_skills()
  if skills ~= nil then
    return skills
  end
  local steer, problem = skill_file("skill", "steer", "SKILL.md")
  if steer == nil then
    return wf.fail("skill_unreadable", "the steer skill could not be read: " .. problem)
  end
  local references = {}
  for at, each in ipairs(REFERENCES) do
    local reference, why = skill_file("reference-" .. at, each[1], each[2] or "SKILL.md")
    if reference == nil then
      return wf.fail("skill_unreadable", "a file the steer skill refers to could not be read: " .. why)
    end
    references[at] = reference
  end
  skills = { skill = steer, references = json.array(references) }
  return skills
end

-- What the run may still spend.
local function money_left()
  return max_cost - cost >= LEAST_BUDGET
end

local function no_money()
  return "the run's limit of " .. max_cost .. " USD leaves no turn"
end

-- One model turn, or nil, why it gave nothing and, when the run's limit is why, "cost". A drop that fails does not cost
-- the others their run.
local function draft(key, read, answers, refused, earlier)
  if not money_left() then
    return nil, no_money(), "cost"
  end
  local given = read_skills()
  local budget = math.min(DRAFT_BUDGET, max_cost - cost)
  local input = {
    drop = read.drop, nodes = json.array(read.nodes), sent_back = json.array(read.sent_back),
    answers = json.array(answers), refused = refused, earlier = earlier, budget_usd = budget,
    skill = given.skill, references = given.references, questions = file.content,
  }
  workflow.children(key, {
    workflow = "forma/intake-draft@1",
    items = { { key = "draft", input = json.encode(input) } },
    concurrency = 1,
    on_failure = "collect_all",
    grants = CHILD_GRANTS,
  })
  local status, body = workflow.child_result(key, "draft")
  if status ~= "completed" then
    local why = tostring(body)
    local failure = string.sub(why, 1, 1) == "{" and json.decode(why) or {}
    -- A run whose cost is not known is taken to have cost all it was allowed.
    why = failure.message or why
    local key = type(failure.key) == "string" and failure.key or ""
    local cause = type(failure.cause) == "table" and tostring(failure.cause.message) or ""
    if type(failure.cost_usd) == "number" then
      cost, unknown = cost + failure.cost_usd, unknown + (failure.unknown_usd or 0)
    else
      -- The draft's first turn was out and nothing came after it: it may have cost its own limit and no more.
      local lost = regex.find(key, [[turn-1$]]) ~= nil and math.min(TURN_BUDGET, budget) or budget
      cost, unknown = cost + lost, unknown + lost
    end
    model_failed = failure.turn or { outcome = "lost" }
    if regex.find(cause, "attempts are used up") ~= nil then
      why = "a model turn was lost: the run stopped before its answer came back, and it is not asked again by itself"
    end
    return nil, "the draft ended " .. status .. ": " .. why
  end
  local done = json.decode(body)
  cost, unknown = cost + done.cost_usd, unknown + (done.unknown_usd or 0)
  skill_sha256 = done.skill_sha256
  return done
end

-- Works one drop into an open proposal. Returns what forma made, or nil and what became of the drop.
local function propose(at, name, id)
  local read, problem = ask_forma("drop-" .. at .. ".read", { "intake", id })
  if read == nil then
    return nil, "failed", problem
  elseif #json.encode(json.encode(read)) > MAX_REQUEST_BYTES then
    return nil, "oversized", "the drop and the graph do not fit one model turn"
  end
  local answers, refused, earlier, refusals = {}, "", "", 0
  for try = 1, MAX_DRAFTS do
    local key = "drop-" .. at .. ".draft-" .. try
    local made, why, limit = draft(key, read, answers, refused, earlier)
    if made == nil then
      return nil, limit or "failed", why
    elseif #made.asks > 0 then
      local more = ask_person(read.drop, made.asks)
      if more == nil then
        return nil, "unanswered", "a question about it was not answered"
      end
      for _, each in ipairs(more) do
        answers[#answers + 1] = each
      end
      refused, earlier = "", ""
    elseif #made.edits == 0 then
      return nil, "nothing", made.text
    else
      local change = {
        graph = read.graph, name = made.name, text = made.text, undo = made.undo,
        edits = json.array(made.edits), statements = json.array(made.statements),
      }
      local ran = forma("drop-" .. at .. ".propose-" .. try, { "propose", "--edits", "-", "--from", id, "--json" }, json.encode(change))
      if ran.stdout.truncated then
        return nil, "failed", "the answer of forma propose is larger than the grant's max_output_bytes"
      elseif ran.passed then
        return json.decode(ran.stdout.text), nil, read.drop
      end
      local answer = ran.stdout.text ~= "" and json.decode(ran.stdout.text) or {}
      if answer.refused == "graph-changed" then
        return nil, "changed", answer.why
      elseif answer.refused ~= "edits" or refusals == MAX_REFUSED then
        return nil, "failed", answer.why or said(ran)
      end
      refusals = refusals + 1
      change.graph = nil
      refused, earlier = cut(answer.why, 8000), json.encode(change)
    end
  end
  return nil, "failed", "it was drafted " .. MAX_DRAFTS .. " times and has no change set"
end

-- Whether text holds words. A script here has no pattern search.
local function holds(text, words)
  for at = 1, #text - #words + 1 do
    if string.sub(text, at, at + #words - 1) == words then
      return true
    end
  end
  return false
end

-- Moves the proposal, or says what forma said. The runner repeats a command that a crash cut off, and forma refuses a
-- move it already made, so a refusal can mean that the proposal is where it should be. In a project folder the move is
-- also committed there: an accepted change always is, and a rejected one is asked to be. Asked again, forma commits what
-- is left, or says why not, and the second result is then true.
local function move(key, id, target, notes)
  local commits = users ~= nil and target == "rejected"
  local function record(reason)
    local argv = { "record", id, target }
    if commits then
      table.insert(argv, 2, "--commit")
    end
    if reason ~= nil and reason ~= "" then
      table.insert(argv, 2, "--notes")
      table.insert(argv, 3, reason)
    end
    return as_the_person(argv)
  end
  local ran = forma(key, record(notes))
  if ran.passed then
    return nil
  end
  local now = ask_forma(key .. ".check", { "query", "record", id })
  if now == nil or now.records[1].status ~= target then
    return said(ran)
  end
  if target ~= "accepted" and not commits then
    return nil
  end
  local again = forma(key .. ".commit", record(nil))
  -- A graph beside its code has no commit to make, and no move leaves "accepted" there.
  if again.passed or holds(said(again), "which no move leaves") then
    return nil
  end
  local why = said(again)
  if again.stderr.text == "" then
    why = (commits and "the change set is rejected" or "the change is applied") .. " and is not committed: " .. why
      .. ". Run forma record "
      .. (commits and "--commit " or "") .. id .. " " .. target .. " in the project's folder."
  end
  return why, true
end

local done, left, not_committed = {}, {}, json.array({})
for at, drop in ipairs(drops) do
  wf.phase("Drop " .. at)
  -- One drop is decided before the next is read, so the next is drafted against the graph as it then is.
  local made, state, more
  if money_left() then
    made, state, more = propose(at, drop.name, drop.id)
  else
    state, more = "cost", no_money()
  end
  if made == nil then
    left[#left + 1] = { drop = drop.name, state = state, why = more }
  else
    local approved, answer = gate(questions[QUESTION].gate, summary_of(more, made))
    local target = approved and "accepted" or "rejected"
    local reason = not approved and answer.reason or nil
    local failed, uncommitted = move("drop-" .. at .. ".record", made.id, target, reason)
    local applied = approved and uncommitted
    if failed ~= nil and approved and not applied then
      failed = failed .. "The proposal is kept. Mend this, then run forma record " .. made.id
        .. " accepted in the project's folder; or run forma record " .. made.id
        .. " rejected there, and the drop can be drafted again."
    elseif failed ~= nil and not approved and not uncommitted and users ~= nil then
      -- What the person gave as the reason is in the command, so that it is not lost.
      local notes = reason ~= nil and reason ~= "" and "--notes " .. word(reason) .. " " or ""
      failed = failed .. "The proposal is kept. Mend this, then run forma record --commit " .. notes .. made.id
        .. " rejected in the project's folder."
    end
    if applied then
      not_committed[#not_committed + 1] = made.name .. " is applied to the graph and not committed: see its error, then run "
        .. "forma record " .. made.id .. " accepted in the project's folder."
    elseif uncommitted then
      not_committed[#not_committed + 1] = made.name .. " is rejected and not committed: see its error, then run "
        .. "forma record --commit " .. made.id .. " rejected in the project's folder."
    end
    done[#done + 1] = {
      drop = drop.name, proposal = made.id, name = made.name, gate = answer.key,
      status = (failed == nil or uncommitted and not approved) and target or applied and "applied_not_committed" or "open",
      error = failed,
    }
  end
end

-- A build reads the specs: those that are missing or stale are written and committed, in a project folder. Not where
-- a change could not be committed, which the person mends first.
local specs_left = {}
if users ~= nil and #not_committed == 0 then
  local ran = forma("specs", as_the_person({ "spec", "--commit", "--json" }))
  if ran.passed and not ran.stdout.truncated then
    specs_left = json.decode(ran.stdout.text).left
  else
    not_committed[#not_committed + 1] = "the specs are not written: " .. said(ran)
  end
end

return workflow.complete(json.encode({
  specs_left = json.array(specs_left),
  project = input.project,
  change_sets = json.array(done),
  not_committed = not_committed,
  left = json.array(left),
  waiting = json.array(waiting),
  skill_sha256 = skill_sha256,
  cost_usd = cost,
  unknown_usd = unknown,
  model_failed = model_failed,
  max_cost_usd = max_cost,
}))
