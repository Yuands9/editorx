import "@univerjs/preset-sheets-core/lib/index.css";
import * as modelCommands from "@univerjs/sheets";
import * as viewCommands from "@univerjs/sheets-ui";

export { createUniver, LocaleType, CommandType, ICommandService } from "@univerjs/presets";
export { UniverSheetsCorePreset } from "@univerjs/preset-sheets-core";
export { default as locale } from "@univerjs/preset-sheets-core/locales/zh-CN";
export { default as englishLocale } from "@univerjs/preset-sheets-core/locales/en-US";

const structuralCommand = /^sheet\.command\.(insert-(row|col|multi|range|sheet|defined)|remove-(row|col|sheet|defined)|delete-(row|col|sheet|range)|move-(rows|cols|range|sheet)|copy-sheet|duplicate-sheet|append-row|set-(worksheet-name|sheet-name|worksheet-order|worksheet-hide|worksheet-show|defined-name|protection|frozen|tab-color)|add-.*protection|delete-.*protection|cancel-frozen)/;

export function isUnsupportedSheetCommand(id) {
  return structuralCommand.test(id);
}

export function unsupportedSheetMenu() {
  const menu = {};
  for (const commands of [modelCommands, viewCommands]) {
    for (const command of Object.values(commands)) {
      if (command?.id && isUnsupportedSheetCommand(command.id)) {
        menu[command.id] = { hidden: true, disabled: true };
      }
    }
  }
  return menu;
}
