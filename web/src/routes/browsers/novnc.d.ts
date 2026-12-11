// @novnc/novnc ships no types; this is the part of its RFB API the remote view uses (docs/API.md, 1.7.0).
declare module "@novnc/novnc" {
  export default class RFB {
    constructor(target: HTMLElement, url: string);
    scaleViewport: boolean;
    disconnect(): void;
    addEventListener(type: "disconnect", listener: () => void): void;
  }
}
