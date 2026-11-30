// The field guide: one tiny automation file per kind of ghost. Each is
// checked live on the field guide page, so the traces shown are real output.
import haunted from '../../../examples/haunted-house.yaml';
import fixed from '../../../examples/fixed-house.yaml';
import motion from '../../../examples/motion-light.yaml';

export const EXAMPLES = [
  { id: 'haunted', name: 'A haunted house (five ghosts)', yaml: haunted },
  { id: 'fixed', name: 'The same house, fixed', yaml: fixed },
  { id: 'motion', name: 'The classic motion light', yaml: motion },
];

export const GHOSTS = [
  {
    id: 'never', glyph: '!', name: 'The broken promise',
    short: 'Something you said must never happen, can.',
    yaml: `automation:
  - alias: Unlock when Sam arrives
    trigger: {platform: state, entity_id: person.sam, to: home}
    action:
      - service: lock.unlock
        entity_id: lock.front_door
      - delay: "00:05:00"
      - service: lock.lock
        entity_id: lock.front_door
ghostlint:
  never:
    - {lock.front_door: unlocked, person.sam: not_home}`,
  },
  {
    id: 'loop', glyph: '∞', name: 'The poltergeist loop',
    short: 'Automations set each other off and never settle.',
    yaml: `- alias: Kettle plug follows the kitchen light
  trigger: {platform: state, entity_id: light.kitchen}
  action: [{service: switch.toggle, entity_id: switch.kettle}]
- alias: Kitchen light follows the kettle plug
  trigger: {platform: state, entity_id: switch.kettle}
  action: [{service: light.toggle, entity_id: light.kitchen}]
- alias: Kitchen light on with motion
  trigger: {platform: state, entity_id: binary_sensor.kitchen_motion, to: "on"}
  action: [{service: light.turn_on, entity_id: light.kitchen}]`,
  },
  {
    id: 'fight', glyph: '⇄', name: 'The tug of war',
    short: 'Two automations flip the same device in the same moment.',
    yaml: `- alias: Lamp on with motion
  trigger: {platform: state, entity_id: binary_sensor.lounge_motion, to: "on"}
  action: [{service: light.turn_on, entity_id: light.lamp}]
- alias: Lamp off while the TV is on
  trigger: {platform: state, entity_id: light.lamp, to: "on"}
  condition: [{condition: state, entity_id: switch.tv, state: "on"}]
  action: [{service: light.turn_off, entity_id: light.lamp}]
- alias: TV follows the remote
  trigger: {platform: state, entity_id: binary_sensor.remote}
  action: [{service: switch.toggle, entity_id: switch.tv}]`,
  },
  {
    id: 'dropped', glyph: '↯', name: 'The lost knock',
    short: 'A trigger arrives while the automation is still busy, and vanishes.',
    yaml: motionOnly(),
  },
  {
    id: 'stuck', glyph: '◼', name: 'The stuck switch',
    short: 'Once a device is set, nothing ever sets it back.',
    yaml: `- alias: Fan on when it's steamy
  trigger: {platform: numeric_state, entity_id: sensor.bathroom_humidity, above: 70}
  action: [{service: fan.turn_on, entity_id: fan.bathroom}]`,
  },
  {
    id: 'dead', glyph: '∅', name: 'The sleeping automation',
    short: 'Its trigger and conditions can never line up, so it never runs.',
    yaml: `- alias: Porch light when someone's at the door at night
  trigger: {platform: state, entity_id: binary_sensor.porch_motion, to: "on"}
  condition:
    - condition: state
      entity_id: binary_sensor.porch_motion
      state: "off"
  action: [{service: light.turn_on, entity_id: light.porch}]`,
  },
  {
    id: 'static', glyph: '≠', name: 'The boolean trap',
    short: 'Unquoted on/off becomes true/false in YAML, and never matches.',
    yaml: `- alias: Garage light with the door
  trigger: {platform: state, entity_id: binary_sensor.garage_door, to: on}
  action: [{service: light.turn_on, entity_id: light.garage}]`,
  },
];

function motionOnly() {
  return `- alias: Hall light on with motion
  trigger: {platform: state, entity_id: binary_sensor.hall_motion, to: "on"}
  action: [{service: light.turn_on, entity_id: light.hall}]
- alias: Hall light off two minutes after motion stops
  trigger: {platform: state, entity_id: binary_sensor.hall_motion, to: "off"}
  action:
    - delay: "00:02:00"
    - service: light.turn_off
      entity_id: light.hall`;
}
