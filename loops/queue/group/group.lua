-- Groups the records that ask for the same kind of decision, by driving the plugin's queue skill for one model turn.
-- Input: {"records": [...]}, rows of `forma query record`, oldest first, each with its "brief".
-- Result: {"groups": [{"title", "recommendation", "undo", "records": [{"id", "choice"}]}], "skill_sha256", "cost_usd"}.
-- The groups are in the order of their oldest records, and so are the records in each.

local wf = require("centurion.workflow")

local SKILL = "plugins/forma/skills/queue/SKILL.md"
local MAX_GROUP_RECORDS = 12
-- A group is shown to a person at one gate, whose text Centurion holds to 16 KiB. What the loop adds around a record's
-- name, brief, choice and own recommendation is under 100 bytes.
local MAX_GROUP_BYTES = 15000
local RECORD_MARGIN = 100

local records = json.decode(workflow.input()).records
if #records < 1 then
  return wf.fail("invalid_input", "there are no records to group")
end

local skill = json.decode(workflow.activity("skill", "centurion.read_file@1", json.encode({ path = SKILL })))
if skill.outcome ~= "read" or skill.truncated or skill.encoding ~= "utf8" then
  return wf.fail("skill_unreadable", SKILL .. " could not be read whole: " .. skill.outcome)
end

local asked, place = {}, {}
for index, record in ipairs(records) do
  place[record.id] = index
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
    brief = record.brief,
  }
end
local task = json.encode({ task = "group", records = json.array(asked) })

local schema = {
  type = "object",
  required = json.array({ "groups" }),
  additionalProperties = false,
  properties = {
    groups = {
      type = "array",
      items = {
        type = "object",
        required = json.array({ "title", "recommendation", "records" }),
        additionalProperties = false,
        properties = {
          title = { type = "string" },
          recommendation = { type = "string" },
          records = {
            type = "array",
            items = {
              type = "object",
              required = json.array({ "id", "choice" }),
              additionalProperties = false,
              properties = { id = { type = "string" }, choice = { type = "string" } },
            },
          },
        },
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

-- What a group costs to undo is worked out here and not asked of the model: it is that of its most expensive record.
local RANK = { cheap = 1, costly = 2, ["one-way"] = 3 }
local function undo_of(members)
  local undo = "unstated"
  for _, member in ipairs(members) do
    local each = records[place[member.id]].undo
    if each ~= nil and (undo == "unstated" or RANK[each] > RANK[undo]) then
      undo = each
    end
  end
  return undo
end

-- The groups as the result holds them, or nil and what is wrong with the reply.
local function read_groups(reply)
  local seen, groups = {}, {}
  for at, group in ipairs(reply.groups) do
    if group.title == "" or group.recommendation == "" then
      return nil, "group " .. at .. " has no title or no recommendation"
    elseif #group.records < 1 or #group.records > MAX_GROUP_RECORDS then
      return nil, "the group \"" .. group.title .. "\" has " .. #group.records .. " records, not 1 to " .. MAX_GROUP_RECORDS
    end
    local bytes, members = #group.title + #group.recommendation, {}
    for index, item in ipairs(group.records) do
      if place[item.id] == nil then
        return nil, "it groups " .. item.id .. ", which is not one of the records"
      end
      local record = records[place[item.id]]
      if seen[item.id] then
        return nil, item.id .. " is in more than one place"
      elseif not is_option(record, item.choice) then
        return nil, "the choice for " .. item.id .. " is not one of its options, word for word"
      end
      seen[item.id] = true
      bytes = bytes + #record.name + #record.brief + #item.choice + #(record.recommend or "") + RECORD_MARGIN
      members[index] = { id = item.id, choice = item.choice }
    end
    if bytes > MAX_GROUP_BYTES then
      return nil, "the group \"" .. group.title .. "\" is too long to show at one gate: split it or shorten its text"
    end
    table.sort(members, function(a, b) return place[a.id] < place[b.id] end)
    groups[at] = {
      title = group.title,
      recommendation = group.recommendation,
      undo = undo_of(members),
      records = json.array(members),
    }
  end
  for _, record in ipairs(records) do
    if not seen[record.id] then
      return nil, "it leaves out " .. record.id
    end
  end
  table.sort(groups, function(a, b) return place[a.records[1].id] < place[b.records[1].id] end)
  return groups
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
    max_budget_usd = 2,
    deadline_ms = 600000,
  })
  for _, call in ipairs(reply.model_calls or {}) do
    cost = cost + (type(call.cost_usd) == "number" and call.cost_usd or 0)
  end
  if reply.outcome == "completed" then
    local groups
    groups, problem = read_groups(reply.structured)
    if groups ~= nil then
      return workflow.complete(json.encode({ groups = json.array(groups), skill_sha256 = skill.sha256, cost_usd = cost }))
    end
  elseif reply.outcome == "invalid_output" then
    problem = "it was not the JSON object the task asks for"
  else
    return wf.fail("turn_" .. reply.outcome, "the model turn did not complete: " .. reply.outcome)
  end
end
return wf.fail("invalid_groups", "two replies could not be used; the last: " .. problem)
