import { faImages } from "@fortawesome/free-solid-svg-icons";
import type { ChangeEvent } from "react";
import { Form } from "react-bootstrap";
import { Icon } from "src/components/fragments";

interface Props {
  allowLossless: boolean;
  onSelect: (file: File) => void;
}
export default function ImageFileInput({ allowLossless, onSelect }: Props) {
  const onFileChange = (event: ChangeEvent<HTMLInputElement>) => {
    const input = event.currentTarget;
    const file = input.files?.[0];
    if (!input.validity.valid || !file) return;
    input.value = "";
    onSelect(file);
  };

  return (
    <div className="EditImages-drop">
      <Form.Control
        type="file"
        aria-label="Upload photo"
        onChange={onFileChange}
        accept={[
          ".jpg",
          ".jpeg",
          ".webp",
          ".jfif",
          ...(allowLossless ? [".svg", ".png"] : []),
        ].join(",")}
      />
      <div className="EditImages-placeholder">
        <Icon icon={faImages} />
        <span>Upload photo</span>
      </div>
    </div>
  );
}
