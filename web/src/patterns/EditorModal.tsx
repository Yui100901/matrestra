import { Modal, type ModalProps } from 'antd'
import s from './EditorModal.module.css'

// Keep the title and actions in view as fields are added, including at high zoom.
export default function EditorModal({ confirmLoading, ...props }: ModalProps) {
  return <Modal open centered width={640} mask={{ closable: false }} cancelText="取消"
    classNames={{ container: s.dialog, title: s.title, body: s.body }} confirmLoading={confirmLoading}
    closable={!confirmLoading} keyboard={!confirmLoading} cancelButtonProps={{ disabled: confirmLoading }} {...props} />
}
