import type { InputDescriptor, InputValues } from './protocol.js';

// InputFields shows a text field for each launch input of a plugin, in a draft or in the
// Continue dialog. Each input needs a value before a start, and the server checks this
// again. A value has the rules of a model name, so the fields keep the length limit.
export class InputFields {
  private inputs: InputDescriptor[] = [];
  private fields: HTMLInputElement[] = [];
  // The values of inputs that the plugin does not declare now, for example while the
  // plugin is missing. A draft keeps them, so that a later install shows them again.
  private hidden: InputValues = {};
  private off = false;

  constructor(private readonly box: HTMLElement, private readonly prefix: string, private readonly changed: () => void) {}

  // set shows the fields of the inputs, with the values that they have. Only an own
  // property of values is a value, so that an input ID such as "constructor" gets no
  // value of Object.
  set(inputs: readonly InputDescriptor[] | undefined, values?: InputValues): void {
    this.inputs = [...(inputs ?? [])];
    const declared = new Set(this.inputs.map(input => input.id));
    this.hidden = {};
    for (const [id, value] of Object.entries(values ?? {})) if (!declared.has(id) && value) this.hidden[id] = value;
    this.fields = this.inputs.map(input => {
      const field = document.createElement('input');
      field.id = `${this.prefix}-input-${input.id}`;
      field.type = 'text';
      field.value = values && Object.hasOwn(values, input.id) ? values[input.id] ?? '' : '';
      field.maxLength = 200;
      field.spellcheck = false;
      field.autocomplete = 'off';
      field.required = true;
      field.placeholder = 'Required';
      field.disabled = this.off;
      field.oninput = () => this.changed();
      return field;
    });
    this.box.replaceChildren(...this.inputs.map((input, i) => {
      const label = document.createElement('label');
      label.replaceChildren(document.createTextNode(input.label), this.fields[i]!);
      return label;
    }));
    this.box.hidden = this.inputs.length === 0;
  }

  // The values without the spaces at the ends. An empty field has no value.
  get values(): InputValues {
    const values: InputValues = {};
    this.inputs.forEach((input, i) => {
      const value = this.fields[i]!.value.trim();
      if (value) values[input.id] = value;
    });
    return values;
  }

  // The values of the fields and the values of the inputs that have no field. A save of
  // a draft sends them all while its plugin is missing.
  get allValues(): InputValues { return { ...this.hidden, ...this.values }; }

  // True when an input has no value, so that a start cannot happen yet.
  get missing(): boolean {
    return this.fields.some(field => !field.value.trim());
  }

  // The values as one text. A dialog compares it to tell an edit.
  get value(): string { return JSON.stringify(this.values); }

  set disabled(off: boolean) {
    this.off = off;
    for (const field of this.fields) field.disabled = off;
  }
}
