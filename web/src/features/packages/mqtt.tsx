import { sensors } from './sensors'
import { withMQTT } from './with-mqtt'

export const features = withMQTT(sensors)
