// Short messages that appear over the app and leave by themselves. Unlike
// alert(), they never stop the page, so a running call is not interrupted.
let nextID = 0;
let show = () => {};

export const onToast = (fn) => {
  show = fn;
  return () => (show = () => {});
};

export const toast = (text, kind = "info") => show({ id: ++nextID, text, kind });
