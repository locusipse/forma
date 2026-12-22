-- Writes one brief for each record of a batch and chooses one of its options, by driving the plugin's queue skill for one model turn.
-- Input: {"records": [...]}, 1 to 8 rows of `forma query record`.
-- Result: {"briefs": [{"id", "brief", "choice"}], "skill_sha256", "cost_usd"}, the briefs in the order of the records.

local wf = require("centurion.workflow")

local SKILL = "plugins/forma/skills/queue/SKILL.md"
local MAX_RECORDS = 8
local MAX_BRIEF_BYTES = 700

local records = json.decode(workflow.input()).records
if #records < 1 or #records > MAX_RECORDS then
  return wf.fail("invalid_input", "a batch has 1 to " .. MAX_RECORDS .. " records, not " .. #records)
end

-- The skill is read when the run starts, so the loop follows the plugin's own file and holds no copy of it.
local skill = json.decode(workflow.activity("skill", "centurion.read_file@1", json.encode({ path = SKILL })))
if skill.outcome ~= "read" or skill.truncated or skill.encoding ~= "utf8" then
  return wf.fail("skill_unreadable", SKILL .. " could not be read whole: " .. skill.outcome)
end

local asked = {}
for index, record in ipairs(records) do
  local about = {}
  for at, node in ipairs(record.about) do
    about[at] = { name = node.name, kind = node.kind, intent = node.intent }
  end
  asked[index] = {
    id = record.id,
    kind = record.kind,
    name = record.name,
    text = record.text,
    options = json.array(record.options),
    recommend = record.recommend,
    undo = record.undo,
    about = json.array(about),
  }
end
local task = json.encode({ task = "brief", records = json.array(asked) })

local schema = {
  type = "object",
  required = json.array({ "briefs" }),
  additionalProperties = false,
  properties = {
    briefs = {
      type = "array",
      items = {
        type = "object",
        required = json.array({ "id", "brief", "choice" }),
        additionalProperties = false,
        properties = { id = { type = "string" }, brief = { type = "string" }, choice = { type = "string" } },
      },
    },
  },
}

local function is_option(record, choice)
  for _, option in ipairs(record.options) do
    if option == choice then
      return true
    end
  end
  return false
end

-- The briefs and choices by record, or nil and what is wrong with the reply.
local function read_briefs(reply)
  local known, briefs = {}, {}
  for _, record in ipairs(records) do
    known[record.id] = record
  end
  for _, item in ipairs(reply.briefs) do
    if not known[item.id] then
      return nil, "it briefs " .. item.id .. ", which is not one of the records"
    elseif briefs[item.id] ~= nil then
      return nil, "it briefs " .. item.id .. " twice"
    elseif item.brief == "" or #item.brief > MAX_BRIEF_BYTES then
      return nil, "the brief of " .. item.id .. " is empty or longer than " .. MAX_BRIEF_BYTES .. " bytes"
    elseif not is_option(known[item.id], item.choice) then
      return nil, "the choice for " .. item.id .. " is not one of its options, word for word"
    end
    briefs[item.id] = item
  end
  for _, record in ipairs(records) do
    if briefs[record.id] == nil then
      return nil, "it has no brief for " .. record.id
    end
  end
  return briefs
end

local cost, problem = 0, nil
for _ = 1, 2 do
  local content = { { type = "text", text = "Do the task below." }, { type = "text", text = task } }
  if problem ~= nil then
    content[1].text = "Do the task below. An earlier reply could not be used: " .. problem .. "."
  end
  local reply = wf.model({
    vendor = "claude",
    model = "sonnet",
    effort = "medium",
    system = skill.content,
    messages = { { role = "user", content = content } },
    response_schema = schema,
    max_budget_usd = 1,
    deadline_ms = 300000,
  })
  for _, call in ipairs(reply.model_calls or {}) do
    cost = cost + (type(call.cost_usd) == "number" and call.cost_usd or 0)
  end
  if reply.outcome == "completed" then
    local briefs
    briefs, problem = read_briefs(reply.structured)
    if briefs ~= nil then
      local out = {}
      for index, record in ipairs(records) do
        out[index] = { id = record.id, brief = briefs[record.id].brief, choice = briefs[record.id].choice }
      end
      return workflow.complete(json.encode({ briefs = json.array(out), skill_sha256 = skill.sha256, cost_usd = cost }))
    end
  elseif reply.outcome == "invalid_output" then
    problem = "it was not the JSON object the task asks for"
  else
    return wf.fail("turn_" .. reply.outcome, "the model turn did not complete: " .. reply.outcome)
  end
end
return wf.fail("invalid_briefs", "two replies could not be used; the last: " .. problem)
